package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// LoadClassicalGenerationTarget returns the Book's current completed analysis
// and the content revision a generated Library file belongs to. It returns
// ErrNotFound when the Book has no current analysis.
func (s *PostgresStore) LoadClassicalGenerationTarget(ctx context.Context, owner, bookID string) (domain.ClassicalGenerationTarget, error) {
	row, err := s.queries().GetBookCurrentAnalysisForGeneration(ctx, sqlcgen.GetBookCurrentAnalysisForGenerationParams{Owner: owner, Book: bookID})
	if err != nil {
		return domain.ClassicalGenerationTarget{}, missing(err)
	}
	return domain.ClassicalGenerationTarget{
		AnalysisRunID:     row.AnalysisRunID,
		CorpusID:          row.CorpusID,
		ContentRevisionID: row.ContentRevisionID,
	}, nil
}

// HasCurrentGeneratedLibraryFile reports whether the Book's current content
// revision already has a generated Library file.
func (s *PostgresStore) HasCurrentGeneratedLibraryFile(ctx context.Context, owner, bookID string) (bool, error) {
	has, err := s.queries().HasCurrentGeneratedLibraryFile(ctx, sqlcgen.HasCurrentGeneratedLibraryFileParams{Owner: owner, Book: bookID})
	if err != nil {
		return false, fmt.Errorf("check generated Library file: %w", err)
	}
	return has, nil
}

// ListUnitSentenceTexts returns one unit's published sentence texts in text
// order. The generator compares its cut against them before writing a file.
func (s *PostgresStore) ListUnitSentenceTexts(ctx context.Context, owner, analysisRunID, corpusID, unitID string) ([]string, error) {
	rows, err := s.queries().ListUnitSentences(ctx, sqlcgen.ListUnitSentencesParams{
		Owner: owner, AnalysisRun: analysisRunID, Corpus: corpusID, Unit: unitID,
	})
	if err != nil {
		return nil, fmt.Errorf("list unit sentences: %w", err)
	}
	texts := make([]string, len(rows))
	for i, row := range rows {
		texts[i] = row.SentenceText
	}
	return texts, nil
}

// StoreGeneratedLibraryFile makes a generated file the Book's current Library
// file and joins its Document digest to the content revision's set with the
// library_file origin, in one transaction. The identical bytes already being
// current changes nothing: no new row, no digest write, and the Book keeps its
// feed position. A different file replaces the current row and is marked as
// having replaced a previous generated file, so Book detail can report the
// replace-on-Device notice (ticket #3413).
func (s *PostgresStore) StoreGeneratedLibraryFile(ctx context.Context, file domain.GeneratedLibraryFile) (write domain.GeneratedLibraryFileWrite, err error) {
	if err := validateGeneratedLibraryFile(file); err != nil {
		return domain.GeneratedLibraryFileWrite{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.GeneratedLibraryFileWrite{}, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	replacedPrevious := false
	current, err := q.GetCurrentLibraryFileForGeneration(ctx, sqlcgen.GetCurrentLibraryFileForGenerationParams{Owner: file.OwnerID, Book: file.BookID})
	switch {
	case err == nil:
		if current.Provenance == "generated" && current.Sha256 == file.SHA256 {
			// The confirmed update produced the same bytes, so the Device is not
			// asked to replace anything.
			return domain.GeneratedLibraryFileWrite{Unchanged: true}, nil
		}
		write.SupersededSHA = current.Sha256
		// The notice belongs to a generated file replacing a generated file. A
		// row of any other provenance is not the classical device file this
		// ticket supersedes.
		replacedPrevious = current.Provenance == "generated"
	case errors.Is(err, pgx.ErrNoRows):
	default:
		return domain.GeneratedLibraryFileWrite{}, fmt.Errorf("read current Library file: %w", err)
	}
	if _, err := q.DeleteCurrentLibraryFile(ctx, sqlcgen.DeleteCurrentLibraryFileParams{Owner: file.OwnerID, Book: file.BookID}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return domain.GeneratedLibraryFileWrite{}, fmt.Errorf("delete current Library file: %w", err)
	}
	if err := q.InsertGeneratedCurrentLibraryFile(ctx, sqlcgen.InsertGeneratedCurrentLibraryFileParams{
		Owner: file.OwnerID, Book: file.BookID, Sha256: file.SHA256,
		DocumentDigest: file.DocumentDigest, SizeBytes: file.Size,
		GeneratorVersion: textArg(file.GeneratorVersion), Revision: uuidArg(file.ContentRevisionID),
		ReplacedPrevious: replacedPrevious,
	}); err != nil {
		return domain.GeneratedLibraryFileWrite{}, fmt.Errorf("insert generated Library file: %w", err)
	}
	if err := recordRevisionDocumentDigest(ctx, q, file.OwnerID, file.ContentRevisionID, file.DocumentDigest, domain.DocumentDigestOriginLibraryFile); err != nil {
		return domain.GeneratedLibraryFileWrite{}, err
	}
	return write, tx.Commit(ctx)
}

// BookDeviceFileReplaced reports whether the Book's current generated Library
// file replaced an earlier generated one, which Book detail shows as the
// replace-on-Device notice. It is false for a Book without a generated file and
// for a first generation.
func (s *PostgresStore) BookDeviceFileReplaced(ctx context.Context, owner, bookID string) (bool, error) {
	return s.queries().GetBookGeneratedFileReplacement(ctx, sqlcgen.GetBookGeneratedFileReplacementParams{Owner: owner, Book: bookID})
}

// validateGeneratedLibraryFile refuses a record the database's checks would
// reject, so a bad job fails before it writes a row.
func validateGeneratedLibraryFile(file domain.GeneratedLibraryFile) error {
	switch {
	case !validUUID(file.OwnerID) || !validUUID(file.BookID):
		return errors.New("persistence: generated Library file owner and Book must be UUIDs")
	case len(file.SHA256) != 64:
		return errors.New("persistence: generated Library file SHA-256 must be 64 lowercase hex characters")
	case len(file.DocumentDigest) != 32:
		return errors.New("persistence: generated Library file Document digest must be 32 lowercase hex characters")
	case file.Size <= 0:
		return errors.New("persistence: generated Library file size must be positive")
	case !validUUID(file.ContentRevisionID):
		return errors.New("persistence: generated Library file content revision must be a UUID")
	case file.GeneratorVersion == "":
		return errors.New("persistence: generated Library file generator version is required")
	}
	return nil
}

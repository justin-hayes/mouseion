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
// file, records the unit range each text spine file holds, and joins its
// Document digest to the content revision's set with the library_file origin,
// in one transaction. It returns the SHA-256 of the replaced current file, or
// "" when there was none; the caller owns deleting those bytes once no Library
// file row references them.
func (s *PostgresStore) StoreGeneratedLibraryFile(ctx context.Context, file domain.GeneratedLibraryFile) (superseded string, err error) {
	if err := validateGeneratedLibraryFile(file); err != nil {
		return "", err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	superseded, err = q.DeleteCurrentLibraryFile(ctx, sqlcgen.DeleteCurrentLibraryFileParams{Owner: file.OwnerID, Book: file.BookID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("delete current Library file: %w", err)
	}
	id, err := q.InsertGeneratedCurrentLibraryFile(ctx, sqlcgen.InsertGeneratedCurrentLibraryFileParams{
		Owner: file.OwnerID, Book: file.BookID, Sha256: file.SHA256,
		DocumentDigest: file.DocumentDigest, SizeBytes: file.Size,
		GeneratorVersion: textArg(file.GeneratorVersion), Revision: uuidArg(file.ContentRevisionID),
	})
	if err != nil {
		return "", fmt.Errorf("insert generated Library file: %w", err)
	}
	for _, textRange := range file.TextRanges {
		if err := q.InsertLibraryFileTextRange(ctx, sqlcgen.InsertLibraryFileTextRangeParams{
			LibraryFileID: id, SpineIndex: textRange.SpineIndex,
			StartOffset: textRange.StartOffset, EndOffset: textRange.EndOffset,
		}); err != nil {
			return "", fmt.Errorf("insert Library file text range: %w", err)
		}
	}
	if err := recordRevisionDocumentDigest(ctx, q, file.OwnerID, file.ContentRevisionID, file.DocumentDigest, domain.DocumentDigestOriginLibraryFile); err != nil {
		return "", err
	}
	return superseded, tx.Commit(ctx)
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
	previousSpine := -1
	for _, textRange := range file.TextRanges {
		switch {
		case textRange.SpineIndex <= previousSpine:
			return errors.New("persistence: generated Library file text ranges need unique, ascending spine indexes")
		case textRange.StartOffset < 0 || textRange.EndOffset <= textRange.StartOffset:
			return errors.New("persistence: generated Library file text range start and end must be non-negative with start before end")
		}
		previousSpine = textRange.SpineIndex
	}
	return nil
}

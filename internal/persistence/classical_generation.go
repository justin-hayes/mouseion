package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// LoadClassicalGenerationTarget returns the Book's current completed analysis,
// the content revision a generated Library file belongs to, and the prepared
// definition's own source pin and interpretation version. It returns
// ErrNotFound when the Book has no current analysis or no prepared definition
// for it.
func (s *PostgresStore) LoadClassicalGenerationTarget(ctx context.Context, owner, bookID string) (domain.ClassicalGenerationTarget, error) {
	row, err := s.queries().GetBookCurrentAnalysisForGeneration(ctx, sqlcgen.GetBookCurrentAnalysisForGenerationParams{Owner: owner, Book: bookID})
	if err != nil {
		return domain.ClassicalGenerationTarget{}, missing(err)
	}
	return domain.ClassicalGenerationTarget{
		AnalysisRunID:         row.AnalysisRunID,
		CorpusID:              row.CorpusID,
		ContentRevisionID:     row.ContentRevisionID,
		SourceFileSHA256:      row.SourceFileSha256,
		InterpretationVersion: row.InterpretationVersion,
		DefinitionRevision:    row.DefinitionRevision,
		SourceFileName:        row.SourceFileName,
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

// RecordClassicalGenerationFailure writes a generation job's stable failure
// code to its River job metadata, the key river.RecordOutput uses and the
// EPUB acquisition result already reads. It never writes a Book preparation
// failure: a device file that could not be made leaves the Book readable.
func (s *PostgresStore) RecordClassicalGenerationFailure(ctx context.Context, jobID int64, code domain.BookPreparationCode) error {
	encoded, err := json.Marshal(struct {
		Code domain.BookPreparationCode `json:"code"`
	}{Code: code})
	if err != nil {
		return fmt.Errorf("encode classical generation failure: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE river_job
		SET metadata = jsonb_set(metadata, '{output}', $2::jsonb)
		WHERE id = $1 AND kind = 'generate_classical_library_file'`, jobID, encoded); err != nil {
		return fmt.Errorf("record classical generation failure: %w", err)
	}
	return nil
}

// populateClassicalGenerationFailure attaches the latest generation job's
// failure to a classical Book. A newer queued, running or completed generation
// supersedes it, so Book detail offers Retry only while the latest generation
// failed.
func (s *PostgresStore) populateClassicalGenerationFailure(ctx context.Context, owner string, book *domain.MyBook) error {
	if book.ReadingUnit == nil {
		return nil
	}
	var state, code string
	err := s.pool.QueryRow(ctx, `
		SELECT job.state::text, COALESCE(job.metadata->'output'->>'code', '')
		FROM river_job job
		WHERE job.kind = 'generate_classical_library_file'
		  AND job.args->>'owner_id' = $1
		  AND job.args->>'book_id' = $2
		ORDER BY job.id DESC
		LIMIT 1`, owner, book.Book.ID).Scan(&state, &code)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read classical generation failure: %w", err)
	}
	if state == "discarded" {
		code := domain.BookPreparationCode(code)
		if code == domain.BookPreparationCodeNone {
			// A job can fail before its deferred code write reaches the row, or
			// that write can fail. It is still a failure, never a blank code.
			code = domain.BookPreparationCodeClassicalGenerationFailed
		}
		book.ClassicalGeneration = &domain.ClassicalGenerationFailure{Code: code}
	}
	return nil
}

// StoreGeneratedLibraryFile makes a generated file the Book's current Library
// file, records the unit range each text spine file holds, and joins its
// Document digest to the content revision's set with the library_file origin,
// in one transaction. The identical bytes already being current changes
// nothing: no new row, no digest write, and the Book keeps its feed position. A
// different file replaces the current row and is marked as having replaced a
// previous generated file, so Book detail can report the replace-on-Device
// notice (ticket #3413).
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
	id, err := q.InsertGeneratedCurrentLibraryFile(ctx, sqlcgen.InsertGeneratedCurrentLibraryFileParams{
		Owner: file.OwnerID, Book: file.BookID, Sha256: file.SHA256,
		DocumentDigest: file.DocumentDigest, SizeBytes: file.Size,
		GeneratorVersion: textArg(file.GeneratorVersion), Revision: uuidArg(file.ContentRevisionID),
		ReplacedPrevious: replacedPrevious,
	})
	if err != nil {
		return domain.GeneratedLibraryFileWrite{}, fmt.Errorf("insert generated Library file: %w", err)
	}
	for _, textRange := range file.TextRanges {
		if err := q.InsertLibraryFileTextRange(ctx, sqlcgen.InsertLibraryFileTextRangeParams{
			LibraryFileID: id, SpineIndex: textRange.SpineIndex,
			StartOffset: textRange.StartOffset, EndOffset: textRange.EndOffset,
		}); err != nil {
			return domain.GeneratedLibraryFileWrite{}, fmt.Errorf("insert Library file text range: %w", err)
		}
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

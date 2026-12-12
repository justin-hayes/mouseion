package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ErrImportedBookNotFound reports an import whose Book does not exist for the
// owner.
var ErrImportedBookNotFound = errors.New("persistence: imported Book was not found")

// ErrImportedBookMismatch reports an import whose Book is not the definition's
// Reading unit.
var ErrImportedBookMismatch = errors.New("persistence: imported Book is not the definition's Reading unit")

// ImportedAnalysisWrite identifies one imported analysis to record.
type ImportedAnalysisWrite struct {
	OwnerID string
	BookID  string
	// SourceMaterialID is the imported source material, already stored.
	SourceMaterialID string
	// ContentRevisionID is the revision the source write returned for this
	// import's bytes; the run is keyed on it, not on the current revision.
	ContentRevisionID string
	// ReadingUnitKey is the definition key the Book must be registered for.
	ReadingUnitKey  string
	AnalyzerName    string
	AnalyzerVersion string
	ConfigIdentity  string
	SyntaxState     string
	NativeTagScheme string
}

// ImportedRun is the run a transaction step writes into.
type ImportedRun struct {
	RunID             string
	BookID            string
	SourceMaterialID  string
	ContentRevisionID string
}

// ImportedAnalysisSteps are the writes a caller owns that run inside the
// import's transaction. Both receive the transaction, so a failure in either
// rolls back the run, history and publication together.
type ImportedAnalysisSteps struct {
	// WriteCorpus stores the run's corpus and returns its id.
	WriteCorpus func(ctx context.Context, tx pgx.Tx, run ImportedRun) (corpusID string, err error)
	// Publish promotes the completed run once its corpus is attached.
	Publish func(ctx context.Context, tx pgx.Tx, run ImportedRun) error
}

// ImportedAnalysisResult reports the run the import used.
type ImportedAnalysisResult struct {
	RunID      string
	Reimported bool
}

// WriteImportedAnalysis records an imported analysis in one transaction. It
// takes the owner's advisory lock and the Book row lock, reuses a completed run
// for the same content revision and interpretation (writing nothing), and
// otherwise creates the run, writes its corpus, records processing history,
// completes the run and publishes it.
func (s *PostgresStore) WriteImportedAnalysis(ctx context.Context, in ImportedAnalysisWrite, steps ImportedAnalysisSteps) (result ImportedAnalysisResult, err error) {
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 191))`, in.OwnerID); err != nil {
			return fmt.Errorf("lock imported analysis: %w", err)
		}
		if err := lockImportedBook(ctx, tx, in); err != nil {
			return err
		}
		revisionID := in.ContentRevisionID
		var snapshotID string
		if err := tx.QueryRow(ctx, `SELECT current_snapshot_id::text FROM source_materials WHERE owner_id=$1 AND id=$2`, in.OwnerID, in.SourceMaterialID).Scan(&snapshotID); err != nil {
			return fmt.Errorf("load imported source snapshot: %w", err)
		}
		written, err := writeImportedRun(ctx, tx, in, steps, revisionID, snapshotID)
		result = written
		return err
	})
	if err != nil {
		return ImportedAnalysisResult{}, err
	}
	return result, nil
}

// writeImportedRun reuses the completed run for the revision, or creates,
// fills, completes and publishes a new one, in the caller's transaction.
func writeImportedRun(ctx context.Context, tx pgx.Tx, in ImportedAnalysisWrite, steps ImportedAnalysisSteps, revisionID, snapshotID string) (ImportedAnalysisResult, error) {
	existing, found, err := existingImportedRun(ctx, tx, in, revisionID)
	if err != nil {
		return ImportedAnalysisResult{}, err
	}
	if found {
		return ImportedAnalysisResult{RunID: existing, Reimported: true}, nil
	}
	runID, err := insertImportedRun(ctx, tx, in, revisionID, snapshotID)
	if err != nil {
		return ImportedAnalysisResult{}, err
	}
	run := ImportedRun{RunID: runID, BookID: in.BookID, SourceMaterialID: in.SourceMaterialID, ContentRevisionID: revisionID}
	corpusID, err := steps.WriteCorpus(ctx, tx, run)
	if err != nil {
		return ImportedAnalysisResult{}, err
	}
	if err := completeImportedRun(ctx, tx, in.OwnerID, runID, corpusID); err != nil {
		return ImportedAnalysisResult{}, err
	}
	if err := steps.Publish(ctx, tx, run); err != nil {
		return ImportedAnalysisResult{}, err
	}
	return ImportedAnalysisResult{RunID: runID}, nil
}

// lockImportedBook locks the Book and refuses an import whose Book is not the
// definition's Reading unit.
func lockImportedBook(ctx context.Context, tx pgx.Tx, in ImportedAnalysisWrite) error {
	var bookID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM books WHERE owner_id=$1 AND id=$2 FOR UPDATE`, in.OwnerID, in.BookID).Scan(&bookID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrImportedBookNotFound
		}
		return fmt.Errorf("lock imported Book: %w", err)
	}
	var associated bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM book_reading_units bru
		JOIN reading_units ru ON ru.id = bru.reading_unit_id
		WHERE bru.owner_id=$1 AND bru.book_id=$2 AND ru.definition_key=$3)`,
		in.OwnerID, in.BookID, in.ReadingUnitKey).Scan(&associated); err != nil {
		return fmt.Errorf("check imported Book Reading unit: %w", err)
	}
	if !associated {
		return ErrImportedBookMismatch
	}
	return nil
}

// existingImportedRun reports a completed run for the same revision and
// interpretation version, which makes the import a no-op.
func existingImportedRun(ctx context.Context, tx pgx.Tx, in ImportedAnalysisWrite, revisionID string) (string, bool, error) {
	var runID, state string
	err := tx.QueryRow(ctx, `SELECT id::text, state FROM analysis_runs
		WHERE owner_id=$1 AND content_revision_id=$2 AND analyzer_name=$3 AND analyzer_version=$4 AND config_identity=$5
		FOR UPDATE`, in.OwnerID, revisionID, in.AnalyzerName, in.AnalyzerVersion, in.ConfigIdentity).Scan(&runID, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("check existing imported analysis: %w", err)
	}
	if domain.JobLifecycleState(state) != domain.JobLifecycleCompleted {
		return "", false, fmt.Errorf("persistence: existing imported run is %s", state)
	}
	return runID, true, nil
}

// insertImportedRun records the completed run.
func insertImportedRun(ctx context.Context, tx pgx.Tx, in ImportedAnalysisWrite, revisionID, snapshotID string) (string, error) {
	var nativeTagScheme any
	if in.NativeTagScheme != "" {
		nativeTagScheme = in.NativeTagScheme
	}
	var runID string
	err := tx.QueryRow(ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,attempt_count,syntax_state,native_tag_scheme)
		VALUES($1,$2,$3,$4,$5,$6,$7,'completed',1,$8,$9) RETURNING id::text`,
		in.OwnerID, in.SourceMaterialID, revisionID, snapshotID, in.AnalyzerName, in.AnalyzerVersion, in.ConfigIdentity, in.SyntaxState, nativeTagScheme).Scan(&runID)
	if err != nil {
		return "", fmt.Errorf("insert imported analysis run: %w", err)
	}
	return runID, nil
}

// completeImportedRun records the completion history and attaches the corpus.
func completeImportedRun(ctx context.Context, tx pgx.Tx, ownerID, runID, corpusID string) error {
	details, err := json.Marshal(map[string]any{"source": "classical-import"})
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO processing_history(owner_id,corpus_id,operation,status,details,completed_at) VALUES($1,$2,'analysis','complete',$3,now())`, ownerID, corpusID, details); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE analysis_runs SET corpus_id=$3::uuid,updated_at=now(),completed_at=now() WHERE owner_id=$1 AND id=$2`, ownerID, runID, corpusID)
	return err
}

package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/checked"
)

// SnapshotUnit is one unit of an extracted snapshot, as the analyzer reads it:
// the provenance it echoes back and, when a Project Gutenberg snapshot needs it
// for selection, the unit's text. Offsets are half-open Unicode code points.
type SnapshotUnit struct {
	SnapshotID, UnitID, ManifestID, Title, SourceHref, ResolvedHref, Text string
	Order                                                                 int
	StartOffset, EndOffset                                                uint64
	LandmarkTypes                                                         []string
}

// MarkAnalysisRunRunning starts a queued snapshot run.
func (s *PostgresStore) MarkAnalysisRunRunning(ctx context.Context, owner, runID string) error {
	if err := s.queries().MarkAnalysisRunRunning(ctx, sqlcgen.MarkAnalysisRunRunningParams{OwnerID: owner, RunID: runID}); err != nil {
		return fmt.Errorf("mark analysis run running: %w", err)
	}
	return nil
}

// MarkAnalysisRunAttemptRunning starts the attempt the running River job owns.
func (s *PostgresStore) MarkAnalysisRunAttemptRunning(ctx context.Context, runID string, riverJobID int64) error {
	if err := s.queries().MarkAnalysisRunAttemptRunning(ctx, sqlcgen.MarkAnalysisRunAttemptRunningParams{RunID: runID, RiverJobID: riverJobID}); err != nil {
		return fmt.Errorf("mark analysis run attempt running: %w", err)
	}
	return nil
}

// AnalysisRunState reads a run's state, so the worker can skip a run cancelled
// before it started.
func (s *PostgresStore) AnalysisRunState(ctx context.Context, owner, runID string) (string, error) {
	state, err := s.queries().GetAnalysisRunState(ctx, sqlcgen.GetAnalysisRunStateParams{OwnerID: owner, RunID: runID})
	if err != nil {
		return "", fmt.Errorf("read analysis run state: %w", err)
	}
	return state, nil
}

// RecordAnalysisAttemptFailure fails the attempt of a failed run, keeping a
// cancelled attempt as it is.
func (s *PostgresStore) RecordAnalysisAttemptFailure(ctx context.Context, runID string, riverJobID int64, failureCode string) error {
	if err := s.queries().RecordAnalysisAttemptFailure(ctx, sqlcgen.RecordAnalysisAttemptFailureParams{RunID: runID, RiverJobID: riverJobID, FailureCode: failureCode}); err != nil {
		return fmt.Errorf("record analysis attempt failure: %w", err)
	}
	return nil
}

// InsertAnalysisFailureHistory records one failed analysis in processing
// history.
func (s *PostgresStore) InsertAnalysisFailureHistory(ctx context.Context, owner string, details []byte) error {
	if err := s.queries().InsertAnalysisFailureHistory(ctx, sqlcgen.InsertAnalysisFailureHistoryParams{OwnerID: owner, Details: details}); err != nil {
		return fmt.Errorf("insert analysis failure history: %w", err)
	}
	return nil
}

// RecordAnalysisRunFailure fails a queued or running run, keeping a cancelled
// run as it is.
func (s *PostgresStore) RecordAnalysisRunFailure(ctx context.Context, owner, runID, failureCode string) error {
	if err := s.queries().RecordAnalysisRunFailure(ctx, sqlcgen.RecordAnalysisRunFailureParams{OwnerID: owner, RunID: runID, FailureCode: failureCode}); err != nil {
		return fmt.Errorf("record analysis run failure: %w", err)
	}
	return nil
}

// AnalysisRunMatchesCurrentRevision reports whether a run's source still
// carries the exact revision, snapshot and content digest the run was submitted
// for.
func (s *PostgresStore) AnalysisRunMatchesCurrentRevision(ctx context.Context, owner, runID, sourceID, contentRevisionID, snapshotID, contentDigest string) (bool, error) {
	matches, err := s.queries().AnalysisRunMatchesCurrentRevision(ctx, sqlcgen.AnalysisRunMatchesCurrentRevisionParams{
		RunID: runID, OwnerID: owner, SourceMaterialID: sourceID,
		ContentRevisionID: contentRevisionID, SnapshotID: snapshotID, ContentDigest: contentDigest,
	})
	if err != nil {
		return false, fmt.Errorf("validate analysis source revision: %w", err)
	}
	return matches, nil
}

// SetAnalysisJobProgress records how much of a run the analyzer has finished.
func (s *PostgresStore) SetAnalysisJobProgress(ctx context.Context, owner, runID string, progress int) error {
	if err := s.queries().SetAnalysisJobProgress(ctx, sqlcgen.SetAnalysisJobProgressParams{OwnerID: owner, RunID: runID, Progress: progress}); err != nil {
		return fmt.Errorf("record analysis progress: %w", err)
	}
	return nil
}

// LockAnalysisRunStateTx locks a run and reports its state, so corpus
// persistence can refuse a cancelled or completed run.
func (s *PostgresStore) LockAnalysisRunStateTx(ctx context.Context, tx pgx.Tx, owner, runID string) (string, error) {
	state, err := sqlcgen.New(tx).LockAnalysisRunState(ctx, sqlcgen.LockAnalysisRunStateParams{OwnerID: owner, RunID: runID})
	if err != nil {
		return "", fmt.Errorf("lock analysis run: %w", err)
	}
	return state, nil
}

// FailOrphanedAnalysisRunTx marks a running run without viable River work as
// failed.
func (s *PostgresStore) FailOrphanedAnalysisRunTx(ctx context.Context, tx pgx.Tx, owner, runID, failureCode string) error {
	if err := sqlcgen.New(tx).FailOrphanedAnalysisRun(ctx, sqlcgen.FailOrphanedAnalysisRunParams{OwnerID: owner, RunID: runID, FailureCode: failureCode}); err != nil {
		return fmt.Errorf("fail orphaned analysis run: %w", err)
	}
	return nil
}

// LockAnalysisRunStateByIDTx locks a run by id alone, for resubmission before
// the caller has resolved its owner.
func (s *PostgresStore) LockAnalysisRunStateByIDTx(ctx context.Context, tx pgx.Tx, runID string) (string, error) {
	state, err := sqlcgen.New(tx).LockAnalysisRunStateByID(ctx, runID)
	if err != nil {
		return "", fmt.Errorf("lock analysis run: %w", err)
	}
	return state, nil
}

// FailRunningAnalysisRunTx fails a run that was running when it was resubmitted
// and lost its River work.
func (s *PostgresStore) FailRunningAnalysisRunTx(ctx context.Context, tx pgx.Tx, runID, failureCode string) error {
	if err := sqlcgen.New(tx).FailRunningAnalysisRun(ctx, sqlcgen.FailRunningAnalysisRunParams{RunID: runID, FailureCode: failureCode}); err != nil {
		return fmt.Errorf("fail interrupted analysis run: %w", err)
	}
	return nil
}

// FailOpenAnalysisRunAttemptsTx fails every open or running attempt of a run.
func (s *PostgresStore) FailOpenAnalysisRunAttemptsTx(ctx context.Context, tx pgx.Tx, runID, failureCode string) error {
	if err := sqlcgen.New(tx).FailOpenAnalysisRunAttempts(ctx, sqlcgen.FailOpenAnalysisRunAttemptsParams{RunID: runID, FailureCode: failureCode}); err != nil {
		return fmt.Errorf("fail analysis run attempts: %w", err)
	}
	return nil
}

// IncrementAnalysisRunAttemptTx opens the next attempt of a run and reports its
// number.
func (s *PostgresStore) IncrementAnalysisRunAttemptTx(ctx context.Context, tx pgx.Tx, runID string) (int, error) {
	attempt, err := sqlcgen.New(tx).IncrementAnalysisRunAttempt(ctx, runID)
	if err != nil {
		return 0, fmt.Errorf("open next analysis attempt: %w", err)
	}
	return attempt, nil
}

// InsertAnalysisRunAttemptTx records the queued attempt of a River job.
func (s *PostgresStore) InsertAnalysisRunAttemptTx(ctx context.Context, tx pgx.Tx, runID, owner, sourceID string, attempt int, riverJobID int64) error {
	if err := sqlcgen.New(tx).InsertAnalysisRunAttempt(ctx, sqlcgen.InsertAnalysisRunAttemptParams{
		RunID: runID, OwnerID: owner, SourceMaterialID: sourceID,
		AttemptNumber: attempt, RiverJobID: riverJobID,
	}); err != nil {
		return fmt.Errorf("record analysis run attempt: %w", err)
	}
	return nil
}

// LiveAnalysisAttemptJobIDTx finds the live River job an open attempt of the
// run still names. River owns river_job's schema, so the migration files sqlc
// reads do not contain the table and this statement is hand-written; sqlc
// cannot check it.
func (s *PostgresStore) LiveAnalysisAttemptJobIDTx(ctx context.Context, tx pgx.Tx, kind, runID string) (int64, bool, error) {
	var riverJobID int64
	err := tx.QueryRow(ctx, `SELECT job.id FROM river_job job JOIN analysis_run_attempts attempt ON attempt.river_job_id=job.id AND attempt.run_id=$2::uuid AND attempt.state IN ('queued','running') WHERE job.kind=$1 AND job.args->>'run_id'=$2::text AND job.state IN ('available','pending','running','retryable','scheduled') ORDER BY job.id DESC LIMIT 1`, kind, runID).Scan(&riverJobID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("find live analysis attempt job: %w", err)
	}
	return riverJobID, true, nil
}

// InsertAnalysisCompleteHistoryTx records one completed analysis in processing
// history.
func (s *PostgresStore) InsertAnalysisCompleteHistoryTx(ctx context.Context, tx pgx.Tx, owner, corpusID string, details []byte) error {
	if err := sqlcgen.New(tx).InsertAnalysisCompleteHistory(ctx, sqlcgen.InsertAnalysisCompleteHistoryParams{OwnerID: owner, CorpusID: corpusID, Details: details}); err != nil {
		return fmt.Errorf("insert analysis complete history: %w", err)
	}
	return nil
}

// CompleteAnalysisRunTx completes a run that was not cancelled concurrently,
// stamping the corpus and the analysis's tag and named-entity provenance.
func (s *PostgresStore) CompleteAnalysisRunTx(ctx context.Context, tx pgx.Tx, owner, runID, corpusID, nativeTagScheme string, namedEntityLabels []string) error {
	nativeTag := pgtype.Text{}
	if nativeTagScheme != "" {
		nativeTag = pgtype.Text{String: nativeTagScheme, Valid: true}
	}
	if err := sqlcgen.New(tx).CompleteAnalysisRun(ctx, sqlcgen.CompleteAnalysisRunParams{
		OwnerID: owner, RunID: runID, CorpusID: corpusID,
		NativeTagScheme: nativeTag, NamedEntityLabels: namedEntityLabels,
	}); err != nil {
		return fmt.Errorf("complete analysis run: %w", err)
	}
	return nil
}

// CompleteAnalysisJobTx completes the job row of a run with its corpus and full
// progress.
func (s *PostgresStore) CompleteAnalysisJobTx(ctx context.Context, tx pgx.Tx, owner, runID, corpusID string) error {
	if err := sqlcgen.New(tx).CompleteAnalysisJob(ctx, sqlcgen.CompleteAnalysisJobParams{OwnerID: owner, RunID: runID, CorpusID: corpusID}); err != nil {
		return fmt.Errorf("complete analysis job: %w", err)
	}
	return nil
}

// LockAnalysisPublicationBookTx locks the Book that owns a publication's source
// and reports found=false when the source is not linked to a Book. Both the
// snapshot completion and the publication lock the Book before replacing its
// current-analysis pointer.
func (s *PostgresStore) LockAnalysisPublicationBookTx(ctx context.Context, tx pgx.Tx, owner, sourceID string) (string, bool, error) {
	bookID, err := sqlcgen.New(tx).LockAnalysisPublicationBook(ctx, sqlcgen.LockAnalysisPublicationBookParams{OwnerID: owner, SourceMaterialID: sourceID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("lock Book for analysis publication: %w", err)
	}
	return bookID, true, nil
}

// ListSnapshotUnits loads the units of the exact snapshot and content revision
// the analyzer runs on, with their text.
func (s *PostgresStore) ListSnapshotUnits(ctx context.Context, owner, sourceID, contentRevisionID, snapshotID string) ([]SnapshotUnit, error) {
	rows, err := s.queries().ListSnapshotUnits(ctx, sqlcgen.ListSnapshotUnitsParams{
		OwnerID: owner, SourceMaterialID: sourceID, ContentRevisionID: contentRevisionID, SnapshotID: snapshotID,
	})
	if err != nil {
		return nil, fmt.Errorf("load extracted snapshot: %w", err)
	}
	units := make([]SnapshotUnit, len(rows))
	for i, row := range rows {
		unit, err := snapshotUnitFromRow(row.SnapshotID, row.UnitID, row.UnitOrder, row.ManifestID, row.Title, row.SourceHref, row.ResolvedHref, row.Text, row.StartOffset, row.EndOffset, row.LandmarkTypes)
		if err != nil {
			return nil, err
		}
		units[i] = unit
	}
	return units, nil
}

// ListSnapshotUnitsTx loads the units of the exact snapshot and content
// revision the analyzer runs on, with their text, in the caller's transaction.
func (s *PostgresStore) ListSnapshotUnitsTx(ctx context.Context, tx pgx.Tx, owner, sourceID, contentRevisionID, snapshotID string) ([]SnapshotUnit, error) {
	rows, err := sqlcgen.New(tx).ListSnapshotUnits(ctx, sqlcgen.ListSnapshotUnitsParams{
		OwnerID: owner, SourceMaterialID: sourceID, ContentRevisionID: contentRevisionID, SnapshotID: snapshotID,
	})
	if err != nil {
		return nil, fmt.Errorf("load extracted snapshot: %w", err)
	}
	units := make([]SnapshotUnit, len(rows))
	for i, row := range rows {
		unit, err := snapshotUnitFromRow(row.SnapshotID, row.UnitID, row.UnitOrder, row.ManifestID, row.Title, row.SourceHref, row.ResolvedHref, row.Text, row.StartOffset, row.EndOffset, row.LandmarkTypes)
		if err != nil {
			return nil, err
		}
		units[i] = unit
	}
	return units, nil
}

// ListSnapshotUnitsWithoutText loads the units of the exact snapshot and content
// revision without their text, for snapshots whose selection rules do not read
// it.
func (s *PostgresStore) ListSnapshotUnitsWithoutText(ctx context.Context, owner, sourceID, contentRevisionID, snapshotID string) ([]SnapshotUnit, error) {
	rows, err := s.queries().ListSnapshotUnitsWithoutText(ctx, sqlcgen.ListSnapshotUnitsWithoutTextParams{
		OwnerID: owner, SourceMaterialID: sourceID, ContentRevisionID: contentRevisionID, SnapshotID: snapshotID,
	})
	if err != nil {
		return nil, fmt.Errorf("load extracted snapshot: %w", err)
	}
	units := make([]SnapshotUnit, len(rows))
	for i, row := range rows {
		unit, err := snapshotUnitFromRow(row.SnapshotID, row.UnitID, row.UnitOrder, row.ManifestID, row.Title, row.SourceHref, row.ResolvedHref, row.Text, row.StartOffset, row.EndOffset, row.LandmarkTypes)
		if err != nil {
			return nil, err
		}
		units[i] = unit
	}
	return units, nil
}

// SnapshotHasGutenbergHeader reports whether the snapshot carries a Project
// Gutenberg header unit, the only sign that its text can name Distributor
// content.
func (s *PostgresStore) SnapshotHasGutenbergHeader(ctx context.Context, owner, sourceID, contentRevisionID, snapshotID string) (bool, error) {
	has, err := s.queries().SnapshotHasGutenbergHeader(ctx, sqlcgen.SnapshotHasGutenbergHeaderParams{
		OwnerID: owner, SourceMaterialID: sourceID, ContentRevisionID: contentRevisionID, SnapshotID: snapshotID,
	})
	if err != nil {
		return false, fmt.Errorf("find Gutenberg header unit: %w", err)
	}
	return has, nil
}

func snapshotUnitFromRow(snapshotID, unitID string, unitOrder int64, manifestID, title, sourceHref, resolvedHref, text string, startOffset, endOffset int64, landmarkTypes []byte) (SnapshotUnit, error) {
	order, err := checked.IntFromInt64(unitOrder)
	if err != nil {
		return SnapshotUnit{}, fmt.Errorf("load extracted snapshot unit: %w", err)
	}
	start, err := checked.Uint64FromInt64(startOffset)
	if err != nil {
		return SnapshotUnit{}, fmt.Errorf("load extracted snapshot unit: %w", err)
	}
	end, err := checked.Uint64FromInt64(endOffset)
	if err != nil {
		return SnapshotUnit{}, fmt.Errorf("load extracted snapshot unit: %w", err)
	}
	var landmarks []string
	if err := json.Unmarshal(landmarkTypes, &landmarks); err != nil {
		return SnapshotUnit{}, fmt.Errorf("load extracted snapshot landmark provenance: %w", err)
	}
	return SnapshotUnit{
		SnapshotID: snapshotID, UnitID: unitID, Order: order, ManifestID: manifestID,
		Title: title, SourceHref: sourceHref, ResolvedHref: resolvedHref, Text: text,
		StartOffset: start, EndOffset: end, LandmarkTypes: landmarks,
	}, nil
}

//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/stretchr/testify/require"
)

// snapshotRunFixture is one queued or running snapshot analysis run with its
// River job, analysis job row, attempt and a corpus it may complete into.
type snapshotRunFixture struct {
	owner, bookID, sourceID string
	runID                   string
	riverJobID              int64
	corpusID                string
	contentRevisionID       string
	snapshotID              string
	contentHash             string
}

func newSnapshotRunFixture(t *testing.T, ctx context.Context, store *PostgresStore, state string) snapshotRunFixture {
	t.Helper()
	owner, err := store.CreateUser(ctx, "analysis-snapshot-run-"+uuid.NewString())
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Snapshot run", uuid.NewString(), []domain.ExtractedUnit{
		concordanceUnit(0, "pg-header", "Project Gutenberg", 0, 17),
		concordanceUnit(1, "chapter-1", "Der Text", 19, 27),
	})
	f := snapshotRunFixture{owner: owner.ID, bookID: book.ID, sourceID: source.ID}
	require.NoError(t, store.Pool().QueryRow(ctx, `
		SELECT s.current_content_revision_id::text, s.current_snapshot_id::text,
		       CASE WHEN r.digest_version=1 THEN r.content_digest ELSE s.content_hash END
		FROM source_materials s
		LEFT JOIN source_content_revisions r ON r.owner_id=s.owner_id AND r.source_material_id=s.id
		 AND r.revision_id=s.current_content_revision_id
		WHERE s.owner_id=$1 AND s.id=$2`, owner.ID, source.ID).
		Scan(&f.contentRevisionID, &f.snapshotID, &f.contentHash))
	require.NoError(t, store.PutArtifact(ctx, domain.NormalizedArtifact{
		ContentHash: f.contentHash, Language: "de", SchemaVersion: "1", NormalizationProfile: "de",
		NormalizationVersion: "1", AnalyzerName: "test", AnalyzerVersion: "1",
	}, nil))
	corpus, err := store.PutCorpus(ctx, owner.ID, source.ID, f.contentHash)
	require.NoError(t, err)
	f.corpusID = corpus.ID
	require.NoError(t, store.Pool().QueryRow(ctx, `
		INSERT INTO analysis_runs(owner_id, source_material_id, content_revision_id, snapshot_id,
			analyzer_name, analyzer_version, config_identity, state, attempt_count)
		VALUES($1,$2,$3,$4,'test','1',$5,$6,1) RETURNING id::text`,
		owner.ID, source.ID, f.contentRevisionID, f.snapshotID, source.ID, state).Scan(&f.runID))
	require.NoError(t, store.Pool().QueryRow(ctx, `
		INSERT INTO river_job(kind, args, state, queue, max_attempts, priority, attempt)
		VALUES('analyze_corpus', jsonb_build_object('owner_id', $1::text, 'run_id', $2::text),
		       'running', 'analysis', 1, 1, 0) RETURNING id`, owner.ID, f.runID).Scan(&f.riverJobID))
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO analysis_jobs(river_job_id, owner_id, source_material_id, content_hash, display_number, analysis_run_id)
		VALUES($1,$2,$3,$4,$1,$5)`, f.riverJobID, owner.ID, source.ID, f.contentHash, f.runID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO analysis_run_attempts(run_id, owner_id, source_material_id, attempt_number, river_job_id, state)
		VALUES($1,$2,$3,1,$4,'queued')`, f.runID, owner.ID, source.ID, f.riverJobID)
	require.NoError(t, err)
	return f
}

func (f snapshotRunFixture) runState(t *testing.T, ctx context.Context, store *PostgresStore) string {
	t.Helper()
	var state string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT state FROM analysis_runs WHERE owner_id=$1 AND id=$2`, f.owner, f.runID).Scan(&state))
	return state
}

// TestAnalysisSnapshotRunLifecycle drives one run from queued to completed
// through the store seam, then reads back the job, history and snapshot units.
func TestAnalysisSnapshotRunLifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	f := newSnapshotRunFixture(t, ctx, store, "queued")

	matches, err := store.AnalysisRunMatchesCurrentRevision(ctx, f.owner, f.runID, f.sourceID, f.contentRevisionID, f.snapshotID, f.contentHash)
	require.NoError(t, err)
	require.True(t, matches)

	require.NoError(t, store.MarkAnalysisRunRunning(ctx, f.owner, f.runID))
	require.NoError(t, store.MarkAnalysisRunAttemptRunning(ctx, f.runID, f.riverJobID))
	state, err := store.AnalysisRunState(ctx, f.owner, f.runID)
	require.NoError(t, err)
	require.Equal(t, "running", state)

	require.NoError(t, store.SetAnalysisJobProgress(ctx, f.owner, f.runID, 40))
	var progress int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT progress FROM analysis_jobs WHERE owner_id=$1 AND analysis_run_id=$2`, f.owner, f.runID).Scan(&progress))
	require.Equal(t, 40, progress)

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	defer func() { require.NoError(t, txcleanup.Rollback(ctx, tx)) }()
	locked, err := store.LockAnalysisRunStateTx(ctx, tx, f.owner, f.runID)
	require.NoError(t, err)
	require.Equal(t, "running", locked)
	require.NoError(t, store.InsertAnalysisCompleteHistoryTx(ctx, tx, f.owner, f.corpusID, []byte(`{"run_id":"complete"}`)))
	require.NoError(t, store.CompleteAnalysisRunTx(ctx, tx, f.owner, f.runID, f.corpusID, "universal-dependencies-v2", []string{"ORG", "PERSON"}))
	require.NoError(t, store.CompleteAnalysisJobTx(ctx, tx, f.owner, f.runID, f.corpusID))
	bookID, found, err := store.LockBookForAnalysisPublicationTx(ctx, tx, f.owner, f.sourceID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, f.bookID, bookID)
	require.NoError(t, tx.Commit(ctx))

	require.Equal(t, "completed", f.runState(t, ctx, store))
	var corpusID, nativeTagScheme string
	var labels []string
	require.NoError(t, store.Pool().QueryRow(ctx, `
		SELECT corpus_id::text, COALESCE(native_tag_scheme, ''), named_entity_labels
		FROM analysis_runs WHERE owner_id=$1 AND id=$2`, f.owner, f.runID).
		Scan(&corpusID, &nativeTagScheme, &labels))
	require.Equal(t, f.corpusID, corpusID)
	require.Equal(t, "universal-dependencies-v2", nativeTagScheme)
	require.Equal(t, []string{"ORG", "PERSON"}, labels)
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT progress FROM analysis_jobs WHERE owner_id=$1 AND analysis_run_id=$2`, f.owner, f.runID).Scan(&progress))
	require.Equal(t, 100, progress)

	var completedHistory int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM processing_history WHERE owner_id=$1 AND corpus_id=$2 AND operation='analysis' AND status='complete'`, f.owner, f.corpusID).Scan(&completedHistory))
	require.Equal(t, 1, completedHistory)

	units, err := store.ListSnapshotUnits(ctx, f.owner, f.sourceID, f.contentRevisionID, f.snapshotID)
	require.NoError(t, err)
	require.Len(t, units, 2)
	require.Equal(t, "Der Text", units[1].Text)
	require.Equal(t, 1, units[1].Order)
	require.Equal(t, uint64(19), units[1].StartOffset)

	withoutText, err := store.ListSnapshotUnitsWithoutText(ctx, f.owner, f.sourceID, f.contentRevisionID, f.snapshotID)
	require.NoError(t, err)
	require.Len(t, withoutText, 2)
	require.Empty(t, withoutText[1].Text)
	require.Equal(t, units[1].UnitID, withoutText[1].UnitID)

	tx, err = store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	txUnits, err := store.ListSnapshotUnitsTx(ctx, tx, f.owner, f.sourceID, f.contentRevisionID, f.snapshotID)
	require.NoError(t, err)
	require.Len(t, txUnits, 2)
	require.NoError(t, tx.Rollback(ctx))

	hasHeader, err := store.SnapshotHasGutenbergHeader(ctx, f.owner, f.sourceID, f.contentRevisionID, f.snapshotID)
	require.NoError(t, err)
	require.True(t, hasHeader)
}

// TestAnalysisSnapshotRunRecordsFailure fails one run through each of the three
// failure writes and checks the attempt, history and run rows.
func TestAnalysisSnapshotRunRecordsFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	f := newSnapshotRunFixture(t, ctx, store, "queued")
	require.NoError(t, store.MarkAnalysisRunRunning(ctx, f.owner, f.runID))
	require.NoError(t, store.MarkAnalysisRunAttemptRunning(ctx, f.runID, f.riverJobID))
	code := string(domain.BookPreparationCodeAnalysisFailed)

	require.NoError(t, store.RecordAnalysisAttemptFailure(ctx, f.runID, f.riverJobID, code))
	require.NoError(t, store.InsertAnalysisFailureHistory(ctx, f.owner, []byte(`{"run_id":"failed"}`)))
	require.NoError(t, store.RecordAnalysisRunFailure(ctx, f.owner, f.runID, code))

	require.Equal(t, "failed", f.runState(t, ctx, store))
	var attemptState, failureCode string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT state, failure_code FROM analysis_run_attempts WHERE run_id=$1 AND river_job_id=$2`, f.runID, f.riverJobID).Scan(&attemptState, &failureCode))
	require.Equal(t, "failed", attemptState)
	require.Equal(t, code, failureCode)
	var failedHistory int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM processing_history WHERE owner_id=$1 AND operation='analysis' AND status='failed'`, f.owner).Scan(&failedHistory))
	require.Equal(t, 1, failedHistory)
}

// TestAnalysisSnapshotRunFailsOrphanedAndOpensAttempt covers the orphaned-run
// failure and the resubmission attempt writes, including the live River job
// lookup that decides between them.
func TestAnalysisSnapshotRunFailsOrphanedAndOpensAttempt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	f := newSnapshotRunFixture(t, ctx, store, "running")
	code := string(domain.BookPreparationCodeAnalysisInterrupted)

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	defer func() { require.NoError(t, txcleanup.Rollback(ctx, tx)) }()
	require.NoError(t, store.FailAnalysisRunTx(ctx, tx, f.owner, f.runID, code))
	require.NoError(t, store.FailOpenAnalysisAttemptsTx(ctx, tx, f.runID, code))
	require.NoError(t, tx.Commit(ctx))
	require.Equal(t, "failed", f.runState(t, ctx, store))

	// With every attempt failed, no live River work belongs to the run.
	tx, err = store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	defer func() { require.NoError(t, txcleanup.Rollback(ctx, tx)) }()
	_, err = store.LiveAttemptJobTx(ctx, tx, "analyze_corpus", f.runID)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	state, err := store.LockAnalysisRunStateTx(ctx, tx, f.owner, f.runID)
	require.NoError(t, err)
	require.Equal(t, "failed", state)
	attempt, err := store.IncrementAnalysisRunAttemptTx(ctx, tx, f.runID)
	require.NoError(t, err)
	require.Equal(t, 2, attempt)
	var nextJobID int64
	require.NoError(t, store.Pool().QueryRow(ctx, `
		INSERT INTO river_job(kind, args, state, queue, max_attempts, priority, attempt)
		VALUES('analyze_corpus', jsonb_build_object('owner_id', $1::text, 'run_id', $2::text),
		       'running', 'analysis', 1, 1, 0) RETURNING id`, f.owner, f.runID).Scan(&nextJobID))
	require.NoError(t, store.InsertAnalysisRunAttemptTx(ctx, tx, AnalysisAttempt{RunID: f.runID, OwnerID: f.owner, SourceMaterialID: f.sourceID, AttemptNumber: attempt, RiverJobID: nextJobID}))
	liveID, err := store.LiveAttemptJobTx(ctx, tx, "analyze_corpus", f.runID)
	require.NoError(t, err)
	require.Equal(t, nextJobID, liveID)
	require.NoError(t, tx.Rollback(ctx))

	// A run resubmitted while running and without River work fails its running
	// row and open attempts.
	running := newSnapshotRunFixture(t, ctx, store, "running")
	tx, err = store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	defer func() { require.NoError(t, txcleanup.Rollback(ctx, tx)) }()
	require.NoError(t, store.FailAnalysisRunTx(ctx, tx, running.owner, running.runID, code))
	require.NoError(t, tx.Commit(ctx))
	require.Equal(t, "failed", running.runState(t, ctx, store))
}

// TestAnalysisSnapshotRunStoreReportsCancelledContext proves each store method
// returns the database error of a cancelled context rather than a nil result.
func TestAnalysisSnapshotRunStoreReportsCancelledContext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	f := newSnapshotRunFixture(t, ctx, store, "queued")
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	defer func() { require.NoError(t, txcleanup.Rollback(ctx, tx)) }()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	code := string(domain.BookPreparationCodeAnalysisFailed)

	require.Error(t, store.MarkAnalysisRunRunning(cancelled, f.owner, f.runID))
	require.Error(t, store.MarkAnalysisRunAttemptRunning(cancelled, f.runID, f.riverJobID))
	_, err = store.AnalysisRunState(cancelled, f.owner, f.runID)
	require.Error(t, err)
	require.Error(t, store.RecordAnalysisAttemptFailure(cancelled, f.runID, f.riverJobID, code))
	require.Error(t, store.InsertAnalysisFailureHistory(cancelled, f.owner, []byte(`{}`)))
	require.Error(t, store.RecordAnalysisRunFailure(cancelled, f.owner, f.runID, code))
	_, err = store.AnalysisRunMatchesCurrentRevision(cancelled, f.owner, f.runID, f.sourceID, f.contentRevisionID, f.snapshotID, f.contentHash)
	require.Error(t, err)
	require.Error(t, store.SetAnalysisJobProgress(cancelled, f.owner, f.runID, 10))
	_, err = store.LockAnalysisRunStateTx(cancelled, tx, f.owner, f.runID)
	require.Error(t, err)
	require.Error(t, store.FailAnalysisRunTx(cancelled, tx, f.owner, f.runID, code))
	require.Error(t, store.FailOpenAnalysisAttemptsTx(cancelled, tx, f.runID, code))
	_, err = store.IncrementAnalysisRunAttemptTx(cancelled, tx, f.runID)
	require.Error(t, err)
	require.Error(t, store.InsertAnalysisRunAttemptTx(cancelled, tx, AnalysisAttempt{RunID: f.runID, OwnerID: f.owner, SourceMaterialID: f.sourceID, AttemptNumber: 2, RiverJobID: f.riverJobID}))
	_, err = store.LiveAttemptJobTx(cancelled, tx, "analyze_corpus", f.runID)
	require.Error(t, err)
	require.Error(t, store.InsertAnalysisCompleteHistoryTx(cancelled, tx, f.owner, f.corpusID, []byte(`{}`)))
	require.Error(t, store.CompleteAnalysisRunTx(cancelled, tx, f.owner, f.runID, f.corpusID, "", nil))
	require.Error(t, store.CompleteAnalysisJobTx(cancelled, tx, f.owner, f.runID, f.corpusID))
	_, _, err = store.LockBookForAnalysisPublicationTx(cancelled, tx, f.owner, f.sourceID)
	require.Error(t, err)
	_, err = store.ListSnapshotUnits(cancelled, f.owner, f.sourceID, f.contentRevisionID, f.snapshotID)
	require.Error(t, err)
	_, err = store.ListSnapshotUnitsTx(cancelled, tx, f.owner, f.sourceID, f.contentRevisionID, f.snapshotID)
	require.Error(t, err)
	_, err = store.ListSnapshotUnitsWithoutText(cancelled, f.owner, f.sourceID, f.contentRevisionID, f.snapshotID)
	require.Error(t, err)
	_, err = store.SnapshotHasGutenbergHeader(cancelled, f.owner, f.sourceID, f.contentRevisionID, f.snapshotID)
	require.Error(t, err)
}

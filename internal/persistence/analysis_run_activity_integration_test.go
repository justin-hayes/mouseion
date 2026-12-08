//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seededAnalysisRun is one Book's latest analysis run as the evidence view reads
// it, with its newest attempt and River job.
type seededAnalysisRun struct {
	bookID, sourceID, runID string
	riverJobID              int64
}

// seedAnalysisRun seeds a Book whose latest analysis run is in runState, with
// one attempt created at queuedAt and started at startedAt (nil while queued),
// and a River job for the run in riverState.
func seedAnalysisRun(t *testing.T, ctx context.Context, pool *pgxpool.Pool, store *PostgresStore, owner, title, runState string, queuedAt time.Time, startedAt *time.Time, riverState string) seededAnalysisRun {
	t.Helper()
	failed := insertFailedAnalysisJob(t, ctx, pool, store, owner, title, 0, queuedAt)
	// The helper always numbers its job 1; renumber it so the owner can hold
	// several.
	var runID string
	require.NoError(t, pool.QueryRow(ctx, `UPDATE analysis_jobs SET display_number=river_job_id+1000 WHERE river_job_id=$1 RETURNING analysis_run_id::text`, failed.jobID).Scan(&runID))
	_, err := pool.Exec(ctx, `UPDATE analysis_runs SET state=$2, failure_code=NULL, started_at=$3 WHERE id=$1`, runID, runState, startedAt)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		UPDATE river_job SET kind='analyze_corpus', args=args || jsonb_build_object('run_id', $2::text), state=$3::river_job_state,
		       attempted_at=$4, finalized_at=CASE WHEN $3 IN ('discarded','cancelled','completed') THEN now() ELSE NULL END
		WHERE id=$1`, failed.jobID, runID, riverState, startedAt)
	require.NoError(t, err)
	attemptState := runState
	if runState == "completed" {
		attemptState = "failed"
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO analysis_run_attempts(run_id, owner_id, source_material_id, attempt_number, river_job_id, state, created_at, started_at)
		VALUES ($1, $2, $3, 1, $4, $5, $6, $7)`, runID, owner, failed.sourceID, failed.jobID, attemptState, queuedAt, startedAt)
	require.NoError(t, err)
	return seededAnalysisRun{bookID: failed.bookID, sourceID: failed.sourceID, runID: runID, riverJobID: failed.jobID}
}

// activityBook is the read model populateAnalysisRunActivity completes.
func activityBook(run seededAnalysisRun, latest domain.LatestRunSignal) *domain.MyBook {
	return &domain.MyBook{
		Book:     domain.Book{ID: run.bookID},
		Acquired: &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: run.sourceID}, Signals: domain.AnalysisSignals{LatestRun: latest}},
	}
}

// TestPopulateAnalysisRunActivityReadsWhenTheRunWasQueuedOrStarted proves the
// latest run's clock: a queued run counts from its newest attempt's creation,
// a running run from when that attempt started, and a settled run has none.
func TestPopulateAnalysisRunActivityReadsWhenTheRunWasQueuedOrStarted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)
	queuedAt := time.Date(2026, time.December, 3, 10, 0, 0, 0, time.UTC)
	startedAt := queuedAt.Add(5 * time.Minute)

	queued := seedAnalysisRun(t, ctx, f.pool, f.store, f.owner, "Queued", "queued", queuedAt, nil, "available")
	running := seedAnalysisRun(t, ctx, f.pool, f.store, f.owner, "Running", "running", queuedAt, &startedAt, "running")
	settled := seedAnalysisRun(t, ctx, f.pool, f.store, f.owner, "Settled", "failed", queuedAt, &startedAt, "discarded")

	books := []*domain.MyBook{
		activityBook(queued, domain.RunQueued),
		activityBook(running, domain.RunRunning),
		activityBook(settled, domain.RunFailed),
		{Book: domain.Book{ID: "not-acquired"}},
	}
	books[2].Acquired.Signals.RunSince = queuedAt // a stale value is cleared
	require.NoError(t, f.store.populateAnalysisRunActivity(ctx, f.owner, books))

	assert.True(t, queuedAt.Equal(books[0].Acquired.Signals.RunSince), "queued counts from the attempt's creation: %v", books[0].Acquired.Signals.RunSince)
	assert.True(t, startedAt.Equal(books[1].Acquired.Signals.RunSince), "running counts from the attempt's start: %v", books[1].Acquired.Signals.RunSince)
	assert.True(t, books[2].Acquired.Signals.RunSince.IsZero(), "a settled run has no clock")
	assert.Nil(t, books[3].Acquired)

	assert.False(t, books[0].Acquired.Signals.RunWorkGone, "a queued run with an available River job is live")
	assert.False(t, books[1].Acquired.Signals.RunWorkGone, "a running run with a running River job is live")

	t.Run("another owner reads nothing", func(t *testing.T) {
		other := activityBook(running, domain.RunRunning)
		require.NoError(t, f.store.populateAnalysisRunActivity(ctx, "00000000-0000-0000-0000-000000000000", []*domain.MyBook{other}))
		assert.True(t, other.Acquired.Signals.RunSince.IsZero())
	})
}

// TestPopulatePreparationStatusesReadWhenTheLiveJobWasQueuedOrStarted proves
// the EPUB acquisition and Classical preparation clocks: a queued River job
// counts from its creation, a running one from River's attempt.
func TestPopulatePreparationStatusesReadWhenTheLiveJobWasQueuedOrStarted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)
	createdAt := time.Date(2026, time.December, 3, 10, 0, 0, 0, time.UTC)
	attemptedAt := createdAt.Add(time.Minute)

	acquisitionJob := insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, f.epubBookID, nil, "available", createdAt)
	acquisition := &domain.MyBook{Book: domain.Book{ID: f.epubBookID}}
	require.NoError(t, f.store.populateEPUBAcquisitionStatuses(ctx, f.owner, []*domain.MyBook{acquisition}))
	require.NotNil(t, acquisition.EPUBAcquisition)
	assert.Equal(t, domain.JobLifecycleQueued, acquisition.EPUBAcquisition.State)
	assert.True(t, createdAt.Equal(acquisition.EPUBAcquisition.Since), "queued counts from creation: %v", acquisition.EPUBAcquisition.Since)

	_, err := f.pool.Exec(ctx, `UPDATE river_job SET state='running', attempted_at=$2 WHERE id=$1`, acquisitionJob, attemptedAt)
	require.NoError(t, err)
	require.NoError(t, f.store.populateEPUBAcquisitionStatuses(ctx, f.owner, []*domain.MyBook{acquisition}))
	assert.Equal(t, domain.JobLifecycleRunning, acquisition.EPUBAcquisition.State)
	assert.True(t, attemptedAt.Equal(acquisition.EPUBAcquisition.Since), "running counts from River's attempt: %v", acquisition.EPUBAcquisition.Since)

	preparationJob := insertPreparationRiverJob(t, ctx, f.pool, "classical_preparation", f.owner, f.classicalBookID,
		map[string]any{"reading_unit_key": f.readingUnitKey, "definition_revision": f.revision}, "available", createdAt)
	classical := &domain.MyBook{Book: domain.Book{ID: f.classicalBookID}, ReadingUnit: &domain.BookReadingUnit{ReadingUnitKey: f.readingUnitKey, Revision: f.revision}}
	require.NoError(t, f.store.populateClassicalPreparationPointers(ctx, f.owner, []*domain.MyBook{classical}))
	require.NotNil(t, classical.ClassicalPreparation)
	assert.Equal(t, domain.ClassicalPreparationQueued, classical.ClassicalPreparation.State)
	assert.True(t, createdAt.Equal(classical.ClassicalPreparation.Since), "queued counts from creation: %v", classical.ClassicalPreparation.Since)

	_, err = f.pool.Exec(ctx, `UPDATE river_job SET state='running', attempted_at=$2 WHERE id=$1`, preparationJob, attemptedAt)
	require.NoError(t, err)
	require.NoError(t, f.store.populateClassicalPreparationPointers(ctx, f.owner, []*domain.MyBook{classical}))
	assert.Equal(t, domain.ClassicalPreparationRunning, classical.ClassicalPreparation.State)
	assert.True(t, attemptedAt.Equal(classical.ClassicalPreparation.Since), "running counts from River's attempt: %v", classical.ClassicalPreparation.Since)
}

// TestPopulateAnalysisRunActivityDetectsOrphanedRuns proves the orphan rule: a
// queued or running run whose River job is gone, finalized, or discarded has
// no live work, while a scheduled or retryable job still counts as live.
func TestPopulateAnalysisRunActivityDetectsOrphanedRuns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)
	queuedAt := time.Date(2026, time.December, 3, 10, 0, 0, 0, time.UTC)
	startedAt := queuedAt.Add(time.Minute)
	tests := []struct {
		name, runState, riverState string
		deleteJob, gone            bool
	}{
		{name: "running, job discarded", runState: "running", riverState: "discarded", gone: true},
		{name: "running, job completed", runState: "running", riverState: "completed", gone: true},
		{name: "running, job cancelled", runState: "running", riverState: "cancelled", gone: true},
		{name: "running, job deleted", runState: "running", riverState: "running", deleteJob: true, gone: true},
		{name: "queued, job deleted", runState: "queued", riverState: "available", deleteJob: true, gone: true},
		{name: "queued, job retryable", runState: "queued", riverState: "retryable", gone: false},
		{name: "queued, job scheduled", runState: "queued", riverState: "scheduled", gone: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var started *time.Time
			latest := domain.RunQueued
			if tt.runState == "running" {
				started, latest = &startedAt, domain.RunRunning
			}
			run := seedAnalysisRun(t, ctx, f.pool, f.store, f.owner, tt.name, tt.runState, queuedAt, started, tt.riverState)
			if tt.deleteJob {
				_, err := f.pool.Exec(ctx, `DELETE FROM river_job WHERE id=$1`, run.riverJobID)
				require.NoError(t, err)
			}
			book := activityBook(run, latest)
			require.NoError(t, f.store.populateAnalysisRunActivity(ctx, f.owner, []*domain.MyBook{book}))
			assert.Equal(t, tt.gone, book.Acquired.Signals.RunWorkGone)
			assert.Equal(t, tt.gone, book.Classification().Job.Orphaned)
		})
	}
}

// TestPopulateAnalysisRunActivityDetectsFailedPublication proves a completed,
// unpublished run is pending while its River job is live and failed once that
// job is discarded, and that it carries no queued or running clock.
func TestPopulateAnalysisRunActivityDetectsFailedPublication(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)
	queuedAt := time.Date(2026, time.December, 3, 10, 0, 0, 0, time.UTC)
	startedAt := queuedAt.Add(time.Minute)

	publishing := seedAnalysisRun(t, ctx, f.pool, f.store, f.owner, "Publishing", "completed", queuedAt, &startedAt, "running")
	failed := seedAnalysisRun(t, ctx, f.pool, f.store, f.owner, "Publication failed", "completed", queuedAt, &startedAt, "discarded")
	// The stale Book's latest run analysed an older revision and settled long
	// ago; its finished River job is not a failed publication.
	stale := seedAnalysisRun(t, ctx, f.pool, f.store, f.owner, "Stale", "completed", queuedAt, &startedAt, "completed")
	for _, run := range []seededAnalysisRun{publishing, failed} {
		_, err := f.pool.Exec(ctx, `UPDATE analysis_runs r SET content_revision_id=s.current_content_revision_id, snapshot_id=s.current_snapshot_id
			FROM source_materials s WHERE s.id=r.source_material_id AND r.id=$1`, run.runID)
		require.NoError(t, err)
	}
	staleBook := activityBook(stale, domain.RunPublicationPending)
	staleBook.Acquired.Signals.Content = domain.ContentCurrentEPUB
	staleBook.Acquired.Signals.Published = domain.PublishedStale
	books := []*domain.MyBook{activityBook(publishing, domain.RunPublicationPending), activityBook(failed, domain.RunPublicationPending)}
	for _, book := range books {
		book.Acquired.Signals.Content = domain.ContentCurrentEPUB
	}
	require.NoError(t, f.store.populateAnalysisRunActivity(ctx, f.owner, books))

	assert.False(t, books[0].Acquired.Signals.RunWorkGone)
	assert.True(t, books[0].Classification().PublicationPending())
	assert.True(t, books[1].Acquired.Signals.RunWorkGone)
	assert.True(t, books[1].Classification().PublicationFailed())
	for _, book := range books {
		assert.True(t, book.Acquired.Signals.RunSince.IsZero(), "a completed run has no queued or running clock")
	}

	require.NoError(t, f.store.populateAnalysisRunActivity(ctx, f.owner, []*domain.MyBook{staleBook}))
	assert.False(t, staleBook.Acquired.Signals.RunWorkGone, "an older revision's settled run is not a failed publication")
	assert.False(t, staleBook.Classification().PublicationFailed())
	assert.Equal(t, domain.PhaseStale, staleBook.Classification().Phase, "the Book stays out of date")
}

// TestPopulateAnalysisRunActivityDetectsFailedPublicationBesideAPublishedAnalysis
// proves that a Book whose published analysis still matches its content, but
// whose newest run of that content completed and was never published, reads
// that run as awaiting publication, and as failed once its River work is gone.
// The published analysis's own run stays completed.
func TestPopulateAnalysisRunActivityDetectsFailedPublicationBesideAPublishedAnalysis(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)
	queuedAt := time.Date(2026, time.December, 3, 10, 0, 0, 0, time.UTC)
	startedAt := queuedAt.Add(time.Minute)

	publishing := seedAnalysisRun(t, ctx, f.pool, f.store, f.owner, "Re-analysis publishing", "completed", queuedAt, &startedAt, "running")
	failed := seedAnalysisRun(t, ctx, f.pool, f.store, f.owner, "Re-analysis publication failed", "completed", queuedAt, &startedAt, "discarded")
	published := seedAnalysisRun(t, ctx, f.pool, f.store, f.owner, "Published", "completed", queuedAt, &startedAt, "completed")
	for _, run := range []seededAnalysisRun{publishing, failed, published} {
		_, err := f.pool.Exec(ctx, `UPDATE analysis_runs r SET content_revision_id=s.current_content_revision_id, snapshot_id=s.current_snapshot_id
			FROM source_materials s WHERE s.id=r.source_material_id AND r.id=$1`, run.runID)
		require.NoError(t, err)
	}
	analysed := func(run seededAnalysisRun, publishedRunID string) *domain.MyBook {
		book := activityBook(run, domain.RunCompleted)
		book.Book.LanguageState, book.Book.LanguageTag = domain.LanguageChosen, "de"
		book.Acquired.Signals.Content = domain.ContentCurrentEPUB
		book.Acquired.Signals.Published = domain.PublishedCurrent
		book.Acquired.AnalysisRunID = publishedRunID
		return book
	}
	const olderRunID = "00000000-0000-0000-0000-0000000000aa"
	books := []*domain.MyBook{analysed(publishing, olderRunID), analysed(failed, olderRunID), analysed(published, published.runID)}
	require.NoError(t, f.store.populateAnalysisRunActivity(ctx, f.owner, books))

	assert.Equal(t, domain.RunPublicationPending, books[0].Classification().Run)
	assert.True(t, books[0].Classification().AnalysisInEffect(), "the published analysis stays readable")
	assert.Equal(t, domain.BookState{Group: domain.BookStateWait, Condition: domain.ConditionReanalysing}, domain.ClassifyBookState(*books[0], startedAt, nil))

	assert.True(t, books[1].Classification().PublicationFailed())
	assert.Equal(t, domain.RecoveryRetryAnalysis, books[1].Classification().Recovery)
	assert.True(t, books[1].Classification().AnalysisInEffect(), "the published analysis stays readable")
	assert.Equal(t, domain.BookState{Group: domain.BookStateMaybeStuck, Condition: domain.ConditionPublicationFailed}, domain.ClassifyBookState(*books[1], startedAt, nil))

	assert.Equal(t, domain.RunCompleted, books[2].Classification().Run, "the published run is settled")
	assert.False(t, books[2].Acquired.Signals.RunWorkGone)
}

//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAnalysisRunSubmissionRoundTrip walks a submission's writes through the
// store seam: the source inputs, the run, its River handle and first attempt,
// and the reads that resume it (#3781).
func TestAnalysisRunSubmissionRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "analysis-run-submission")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Submission", "analysis-run", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	require.NoError(t, store.LockAnalysisOwnerTx(ctx, tx, owner.ID))
	admitted, err := store.LockBookForAnalysisAdmissionTx(ctx, tx, owner.ID, book.ID)
	require.NoError(t, err)
	require.True(t, admitted)
	admitted, err = store.LockBookForAnalysisAdmissionTx(ctx, tx, owner.ID, uuid.NewString())
	require.NoError(t, err)
	require.False(t, admitted)

	inputs, err := store.AnalysisSubmissionInputsTx(ctx, tx, owner.ID, source.ID)
	require.NoError(t, err)
	t.Run("submission inputs name the source, Book and identity", func(t *testing.T) {
		require.Equal(t, owner.ID, inputs.OwnerID)
		require.Equal(t, source.ID, inputs.SourceMaterialID)
		require.Equal(t, "de", inputs.Language)
		require.Equal(t, "application/epub+zip", inputs.MediaType)
		require.Equal(t, book.ID, inputs.BookID)
		require.NotEmpty(t, inputs.ContentRevisionID)
		require.NotEmpty(t, inputs.SnapshotID)
		require.NotEmpty(t, inputs.ContentHash)
	})
	_, err = store.AnalysisSubmissionInputsTx(ctx, tx, owner.ID, uuid.NewString())
	require.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)

	identity := NewAnalysisRun{
		OwnerID: owner.ID, SourceMaterialID: source.ID, ContentRevisionID: inputs.ContentRevisionID,
		SnapshotID: inputs.SnapshotID, AnalyzerName: "test", AnalyzerVersion: "1", ConfigIdentity: "submission",
	}
	match, err := store.AnalysisRunForSubmissionTx(ctx, tx, owner.ID, identity)
	require.NoError(t, err)
	assert.False(t, match.Found, "no run exists yet")

	runID, err := store.CreateAnalysisRunTx(ctx, tx, identity)
	require.NoError(t, err)
	require.NotEmpty(t, runID)
	match, err = store.AnalysisRunForSubmissionTx(ctx, tx, owner.ID, identity)
	require.NoError(t, err)
	require.True(t, match.Found)
	assert.Equal(t, runID, match.RunID)
	assert.Equal(t, "queued", match.State)

	riverJobID := insertPreparationRiverJob(t, ctx, store.Pool(), "analyze_corpus", owner.ID, book.ID,
		map[string]any{"run_id": runID}, "available", time.Now())
	display, err := store.CreateAnalysisJobTx(ctx, tx, NewAnalysisJob{
		RiverJobID: riverJobID, OwnerID: owner.ID, SourceMaterialID: source.ID,
		ContentHash: inputs.ContentHash, AnalysisRunID: runID,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), display)

	handle, err := store.AnalysisRunHandleTx(ctx, tx, owner.ID, runID)
	require.NoError(t, err)
	t.Run("the run handle reports its River job and display number", func(t *testing.T) {
		require.Equal(t, AnalysisRunHandle{RiverJobID: riverJobID, DisplayNumber: display}, handle)
	})

	require.NoError(t, store.InsertAnalysisRunAttemptTx(ctx, tx, AnalysisAttempt{
		RunID: runID, OwnerID: owner.ID, SourceMaterialID: source.ID, AttemptNumber: 1, RiverJobID: riverJobID,
	}))
	state, err := store.AnalysisRunStateTx(ctx, tx, owner.ID, runID)
	require.NoError(t, err)
	t.Run("the run state reports its queued attempt", func(t *testing.T) {
		require.Equal(t, "queued", state.State)
		require.Equal(t, 1, state.AttemptCount, "the first attempt is counted when the run is created")
		require.NotNil(t, state.Attempt)
		require.Equal(t, 1, state.Attempt.Number)
		require.Equal(t, riverJobID, state.Attempt.RiverJobID)
		require.Equal(t, "queued", state.Attempt.State)
	})

	locked, err := store.LockAnalysisRunStateTx(ctx, tx, owner.ID, runID)
	require.NoError(t, err)
	assert.Equal(t, "queued", locked)

	attempt, err := store.IncrementAnalysisRunAttemptTx(ctx, tx, runID)
	require.NoError(t, err)
	assert.Equal(t, 2, attempt)

	arguments, err := store.AnalysisRunArgumentsTx(ctx, tx, owner.ID, runID)
	require.NoError(t, err)
	t.Run("the run arguments carry the immutable submission identity", func(t *testing.T) {
		require.Equal(t, runID, arguments.RunID)
		require.Equal(t, owner.ID, arguments.OwnerID)
		require.Equal(t, source.ID, arguments.SourceMaterialID)
		require.Equal(t, inputs.ContentRevisionID, arguments.ContentRevisionID)
		require.Equal(t, inputs.SnapshotID, arguments.SnapshotID)
		require.Equal(t, inputs.ContentHash, arguments.ContentHash)
		require.Equal(t, "submission", arguments.ConfigIdentity)
	})

	statusRow, err := store.AnalysisJobStatusRowTx(ctx, tx, owner.ID, riverJobID)
	require.NoError(t, err)
	assert.Equal(t, AnalysisJobStatusRow{
		RiverJobID: riverJobID, DisplayNumber: display, SourceMaterialID: source.ID,
		Progress: 0, CorpusID: "", CreatedAt: statusRow.CreatedAt, AnalysisRunID: runID,
	}, statusRow)
	_, err = store.AnalysisJobStatusRowTx(ctx, tx, owner.ID, riverJobID+1)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	liveID, err := store.LiveAttemptJobTx(ctx, tx, "analyze_corpus", runID)
	require.NoError(t, err)
	assert.Equal(t, riverJobID, liveID)
	liveID, err = store.LiveAnalysisJobIDTx(ctx, tx, "analyze_corpus", owner.ID, runID)
	require.NoError(t, err)
	assert.Equal(t, riverJobID, liveID)
	liveID, err = store.LiveAnalysisJobID(ctx, "analyze_corpus", owner.ID, runID)
	require.NoError(t, err)
	assert.Equal(t, riverJobID, liveID)

	require.NoError(t, tx.Commit(ctx))
}

// TestAnalysisRunControlMovesTheRunAndItsAttempts covers retry, cancellation
// and completion bookkeeping through the store methods that own it (#3781).
func TestAnalysisRunControlMovesTheRunAndItsAttempts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "analysis-run-control")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Control", "analysis-control", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	inputs, err := store.AnalysisSubmissionInputsTx(ctx, tx, owner.ID, source.ID)
	require.NoError(t, err)
	runID, err := store.CreateAnalysisRunTx(ctx, tx, NewAnalysisRun{
		OwnerID: owner.ID, SourceMaterialID: source.ID, ContentRevisionID: inputs.ContentRevisionID,
		SnapshotID: inputs.SnapshotID, AnalyzerName: "test", AnalyzerVersion: "1", ConfigIdentity: "control",
	})
	require.NoError(t, err)

	// A run with no attempt has no live finalization to cancel and no
	// finalization time.
	state, err := store.AnalysisRunStateTx(ctx, tx, owner.ID, runID)
	require.NoError(t, err)
	assert.Nil(t, state.Attempt)
	_, err = store.LiveFinalizationAttemptTx(ctx, tx, runID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	finalizedAt, err := store.AnalysisRunAttemptFinalizedAtTx(ctx, tx, runID, 0)
	require.NoError(t, err)
	assert.Nil(t, finalizedAt)

	riverJobID := insertPreparationRiverJob(t, ctx, store.Pool(), "analyze_corpus", owner.ID, book.ID,
		map[string]any{"run_id": runID}, "running", time.Now())
	require.NoError(t, store.InsertAnalysisRunAttemptTx(ctx, tx, AnalysisAttempt{
		RunID: runID, OwnerID: owner.ID, SourceMaterialID: source.ID, AttemptNumber: 1, RiverJobID: riverJobID,
	}))
	liveAttempt, err := store.LiveFinalizationAttemptTx(ctx, tx, runID)
	require.NoError(t, err)
	assert.Equal(t, riverJobID, liveAttempt)

	// Cancelling the finalization attempt settles it and stamps its time.
	require.NoError(t, store.CancelAnalysisRunAttemptTx(ctx, tx, runID, riverJobID))
	finalizedAt, err = store.AnalysisRunAttemptFinalizedAtTx(ctx, tx, runID, 1)
	require.NoError(t, err)
	require.NotNil(t, finalizedAt)

	// Failing the run and its open attempts moves it and records the code.
	require.NoError(t, store.FailAnalysisRunTx(ctx, tx, owner.ID, runID, string(domain.BookPreparationCodeAnalysisInterrupted)))
	require.NoError(t, store.FailOpenAnalysisAttemptsTx(ctx, tx, runID, string(domain.BookPreparationCodeAnalysisInterrupted)))
	state, err = store.AnalysisRunStateTx(ctx, tx, owner.ID, runID)
	require.NoError(t, err)
	assert.Equal(t, "failed", state.State)
	assert.Equal(t, string(domain.BookPreparationCodeAnalysisInterrupted), state.FailureCode)

	// A retry resets the run and records its history.
	require.NoError(t, store.ResetAnalysisRunQueuedTx(ctx, tx, owner.ID, runID))
	require.NoError(t, store.RecordAnalysisRequeuedHistoryTx(ctx, tx, owner.ID, []byte(`{"run_id":"`+runID+`"}`)))
	state, err = store.AnalysisRunStateTx(ctx, tx, owner.ID, runID)
	require.NoError(t, err)
	assert.Equal(t, "queued", state.State)
	assert.Empty(t, state.FailureCode)

	// Cancelling an active run reports it, and a second cancellation reports
	// nothing left to cancel.
	cancelled, err := store.CancelAnalysisRunTx(ctx, tx, owner.ID, runID)
	require.NoError(t, err)
	assert.True(t, cancelled)
	require.NoError(t, store.CancelOpenAnalysisAttemptsTx(ctx, tx, runID))
	cancelled, err = store.CancelAnalysisRunTx(ctx, tx, owner.ID, runID)
	require.NoError(t, err)
	assert.False(t, cancelled)
	state, err = store.AnalysisRunStateTx(ctx, tx, owner.ID, runID)
	require.NoError(t, err)
	assert.Equal(t, "cancelled", state.State)

	require.NoError(t, tx.Commit(ctx))
}

// TestGetCompletedAnalysisReadsOnlyAConsistentChain proves the completed result
// only names a run whose whole source, corpus, artifact and job chain agrees
// (#3781).
func TestGetCompletedAnalysisReadsOnlyAConsistentChain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "analysis-completed")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Completed", "analysis-completed", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, nil)
	var runID string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT analysis_run_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`,
		owner.ID, book.ID).Scan(&runID))
	var corpusID string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT id::text FROM corpora WHERE owner_id=$1 AND analysis_run_id=$2`, owner.ID, runID).Scan(&corpusID))
	riverJobID := insertPreparationRiverJob(t, ctx, store.Pool(), "analyze_corpus", owner.ID, book.ID,
		map[string]any{"run_id": runID}, "completed", time.Now())
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO analysis_jobs(river_job_id, owner_id, source_material_id, content_hash, display_number, analysis_run_id)
		VALUES ($1, $2, $3, $4, 1, $5)`, riverJobID, owner.ID, source.ID, source.ContentHash, runID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
		UPDATE corpora SET analyzable_token_count=2, distinct_lemma_count=2, sentence_count=1,
		       normalized_token_count=3, empty_sentence_count=0, median_sentence_token_count=3,
		       p90_sentence_token_count=3, long_sentence_count=0
		WHERE owner_id=$1 AND id=$2`, owner.ID, corpusID)
	require.NoError(t, err)

	result, err := store.GetCompletedAnalysis(ctx, owner.ID, source.ID, runID)
	require.NoError(t, err)
	assert.Equal(t, runID, result.RunID)
	assert.Equal(t, owner.ID, result.OwnerID)
	assert.Equal(t, source.ID, result.SourceMaterialID)
	assert.Equal(t, riverJobID, result.JobID)
	assert.Equal(t, int64(1), result.DisplayNumber)
	assert.Equal(t, corpusID, result.Corpus.ID)
	assert.Equal(t, "complete", result.Corpus.Status)
	assert.Equal(t, "de", result.Artifact.Language)
	require.NotNil(t, result.Corpus.Statistics)
	assert.Equal(t, int64(2), result.Corpus.Statistics.AnalyzableTokenCount)
	require.NotNil(t, result.Corpus.Statistics.TextProfile)
	assert.Equal(t, int64(1), result.Corpus.Statistics.TextProfile.SentenceCount)
	assert.InDelta(t, 3.0, result.Corpus.Statistics.TextProfile.MedianSentenceTokenCount, 0.0001)

	_, err = store.GetCompletedAnalysis(ctx, uuid.NewString(), source.ID, runID)
	require.ErrorIs(t, err, domain.ErrNotFound)
}

// TestAnalysisRunStoreReportsCancelledContext proves every run method surfaces
// a cancelled context instead of inventing an empty result (#3781).
func TestAnalysisRunStoreReportsCancelledContext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "analysis-run-cancelled")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Cancelled", "analysis-cancelled", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	runID := uuid.NewString()
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = store.BeginReadOnly(cancelled)
	require.Error(t, err)
	require.Error(t, store.LockAnalysisOwnerTx(cancelled, tx, owner.ID))
	_, err = store.LockBookForAnalysisAdmissionTx(cancelled, tx, owner.ID, book.ID)
	require.Error(t, err)
	_, err = store.AnalysisSubmissionInputsTx(cancelled, tx, owner.ID, source.ID)
	require.Error(t, err)
	_, err = store.AnalysisRunForSubmissionTx(cancelled, tx, owner.ID, NewAnalysisRun{})
	require.Error(t, err)
	_, err = store.AnalysisRunHandleTx(cancelled, tx, owner.ID, runID)
	require.Error(t, err)
	_, err = store.LiveAttemptJobTx(cancelled, tx, "analyze_corpus", runID)
	require.Error(t, err)
	_, err = store.LockAnalysisRunStateTx(cancelled, tx, owner.ID, runID)
	require.Error(t, err)
	require.Error(t, store.FailAnalysisRunTx(cancelled, tx, owner.ID, runID, "analysis_failed"))
	require.Error(t, store.FailOpenAnalysisAttemptsTx(cancelled, tx, runID, "analysis_failed"))
	_, err = store.IncrementAnalysisRunAttemptTx(cancelled, tx, runID)
	require.Error(t, err)
	require.Error(t, store.InsertAnalysisRunAttemptTx(cancelled, tx, AnalysisAttempt{}))
	_, err = store.AnalysisRunStateTx(cancelled, tx, owner.ID, runID)
	require.Error(t, err)
	_, err = store.AnalysisRunAttemptFinalizedAtTx(cancelled, tx, runID, 1)
	require.Error(t, err)
	_, err = store.AnalysisJobStatusRowTx(cancelled, tx, owner.ID, 1)
	require.Error(t, err)
	_, err = store.LiveFinalizationAttemptTx(cancelled, tx, runID)
	require.Error(t, err)
	require.Error(t, store.CancelAnalysisRunAttemptTx(cancelled, tx, runID, 1))
	_, err = store.CancelAnalysisRunTx(cancelled, tx, owner.ID, runID)
	require.Error(t, err)
	require.Error(t, store.CancelOpenAnalysisAttemptsTx(cancelled, tx, runID))
	require.Error(t, store.ResetAnalysisRunQueuedTx(cancelled, tx, owner.ID, runID))
	require.Error(t, store.RecordAnalysisRequeuedHistoryTx(cancelled, tx, owner.ID, nil))
	_, err = store.CreateAnalysisRunTx(cancelled, tx, NewAnalysisRun{})
	require.Error(t, err)
	_, err = store.CreateAnalysisJobTx(cancelled, tx, NewAnalysisJob{})
	require.Error(t, err)
	_, err = store.LiveAnalysisJobIDTx(cancelled, tx, "analyze_corpus", owner.ID, runID)
	require.Error(t, err)
	_, err = store.LiveAnalysisJobID(cancelled, "analyze_corpus", owner.ID, runID)
	require.Error(t, err)
	_, err = store.AnalysisRunArgumentsTx(cancelled, tx, owner.ID, runID)
	require.Error(t, err)
	_, err = store.GetCompletedAnalysis(cancelled, owner.ID, source.ID, runID)
	require.Error(t, err)
	require.NotErrorIs(t, err, domain.ErrNotFound)

	require.NoError(t, tx.Rollback(ctx))
}

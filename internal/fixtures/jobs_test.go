package fixtures

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFixtureAnalysisJobsExposeTheSharedLifecycle(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	analysis := Analysis{Store: store}

	jobs, err := store.ListBookPreparationJobs(ctx, OwnerID)
	require.NoError(t, err)
	require.NotEmpty(t, jobs)
	byID := map[int64]domain.BookPreparationJob{}
	for i, job := range jobs {
		if i > 0 {
			assert.False(t, job.CreatedAt.After(jobs[i-1].CreatedAt), "newest first")
		}
		assert.NotEmpty(t, job.BookID, "every fixture row links to its Book")
		assert.NotEmpty(t, job.BookTitle, "every fixture row names its Book")
		if job.Kind != domain.BookPreparationKindAnalysis {
			continue
		}
		require.NotNil(t, job.Progress, "analysis rows report progress")
		// Job 43 is both the failed analysis and one history row; keep the
		// failed one.
		if job.JobID != 43 || job.BookID == "fixture-failed" {
			byID[job.JobID] = job
		}
	}
	running := byID[fixtureCancellableJobID]
	assert.Equal(t, domain.JobLifecycleRunning, running.Lifecycle)
	assert.Equal(t, fixtureRunningSourceID, running.BookID)
	assert.Nil(t, running.FinishedAt, "a running job has not finished")

	published := byID[42]
	assert.Equal(t, domain.JobLifecycleCompleted, published.Lifecycle)
	assert.Equal(t, domain.BookPreparationStageFinalize, published.Stage)
	assert.Equal(t, 2, published.Attempt)
	require.NotNil(t, published.FinishedAt)

	failed := byID[43]
	assert.Equal(t, "fixture-failed", failed.BookID)
	assert.Equal(t, "Fehlgeschlagene Analyse", failed.BookTitle)
	assert.Equal(t, domain.JobLifecycleFailed, failed.Lifecycle)
	assert.Equal(t, domain.BookPreparationStageAnalysis, failed.Stage)

	completed, err := analysis.Get(ctx, OwnerID, 42)
	require.NoError(t, err)
	assert.Equal(t, domain.JobLifecycleCompleted, completed.Lifecycle)
	assert.Equal(t, domain.BookPreparationStageFinalize, completed.Stage)

	failedStatus, err := analysis.Get(ctx, OwnerID, 43)
	require.NoError(t, err)
	assert.Equal(t, domain.JobLifecycleFailed, failedStatus.Lifecycle)
	assert.Equal(t, domain.BookPreparationStageAnalysis, failedStatus.Stage)

	cancelled, err := analysis.Cancel(ctx, OwnerID, fixtureCancellableJobID)
	require.NoError(t, err)
	assert.Equal(t, domain.JobLifecycleCancelled, cancelled.Lifecycle)
	assert.Equal(t, fixtureRunningSourceID, cancelled.SourceMaterialID)
}

func TestFixturePreparationJobsCoverEveryActivitySection(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	jobs, err := store.ListBookPreparationJobs(ctx, OwnerID)
	require.NoError(t, err)
	acquisitions := map[string]domain.BookPreparationJob{}
	for _, job := range jobs {
		if job.Kind == domain.BookPreparationKindEPUBAcquisition {
			acquisitions[job.BookID] = job
		}
	}
	assert.Equal(t, domain.JobLifecycleCompleted, acquisitions[fixtureRunningSourceID].Lifecycle)
	assert.Equal(t, domain.BookPreparationCodeSourceFormatUnknown, acquisitions[unusableFileBookID].Code)

	other, err := store.ListBookPreparationJobs(ctx, "another-owner")
	require.NoError(t, err)
	for _, job := range other {
		assert.NotEqual(t, domain.BookPreparationKindEPUBAcquisition, job.Kind, "the canned acquisitions are the fixture learner's")
	}
}

func TestFinishFixturePreparationPublishesTheRunningAnalysis(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	now := time.Now()
	assert.False(t, store.FinishFixturePreparation("fixture-failed", now), "a Book with no running job has nothing to finish")
	require.True(t, store.FinishFixturePreparation(fixtureRunningSourceID, now))

	ids, err := store.BooksInPreparation(ctx, OwnerID)
	require.NoError(t, err)
	assert.NotContains(t, ids, fixtureRunningSourceID)
	book, err := store.GetBookDetail(ctx, OwnerID, fixtureRunningSourceID)
	require.NoError(t, err)
	state := domain.ClassifyBookState(book, now, nil)
	assert.False(t, state.Group.Preparing(), "the Book is no longer preparing")
	assert.False(t, state.NeedsAction())
}

func TestFixtureAnalysisJobHandlesAreFixed(t *testing.T) {
	ctx := context.Background()
	analysis := Analysis{Store: NewStore()}

	submitted, err := analysis.SubmitReadingBookAnalysis(ctx, OwnerID, SourceID, ResultRunID)
	require.NoError(t, err)
	assert.Equal(t, domain.AnalysisJobHandle{ID: 42, DisplayNumber: 1, RunID: ResultRunID}, submitted)

	retried, err := analysis.Retry(ctx, OwnerID, 42)
	require.NoError(t, err)
	assert.Equal(t, domain.AnalysisJobHandle{ID: 43, DisplayNumber: 2}, retried)

	generation, err := analysis.RetryClassicalGeneration(ctx, OwnerID, SourceID)
	require.NoError(t, err)
	assert.Equal(t, domain.ClassicalGenerationHandle{}, generation)

	completed, err := analysis.GetCompletedAnalysis(ctx, OwnerID, SourceID, ResultRunID)
	require.NoError(t, err)
	assert.Equal(t, ResultRunID, completed.RunID)
	assert.Equal(t, SourceID, completed.Source.ID)

	_, err = analysis.Cancel(ctx, OwnerID, 42)
	assert.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)
}

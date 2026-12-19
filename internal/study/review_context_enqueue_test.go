package study

import (
	"errors"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// enqueueWord is a Mature, non-held word with no ready Review context, due at
// the given time.
func enqueueWord(id string, due time.Time) domain.StudyProgress {
	return domain.StudyProgress{
		ID: id, StudyItem: domain.WordItem("de", "lemma-"+id, "NOUN", ""),
		Memory: domain.StudyMemory{State: domain.StudyStateReview, ScheduledDays: domain.MatureDays, Due: due},
	}
}

// assertReviewContextBatch checks that one InsertManyTx call carried exactly the
// expected words, in order, each with the Review-context job options.
func assertReviewContextBatch(t *testing.T, client *recordingRiver, wantIDs ...string) {
	t.Helper()
	require.Len(t, client.insertMany, 1, "one InsertManyTx call queues every word")
	params := client.insertMany[0]
	require.Len(t, params, len(wantIDs))
	for i, wantID := range wantIDs {
		args, ok := params[i].Args.(PrepareReviewContextArgs)
		require.True(t, ok, "job %d is a Review-context preparation", i)
		assert.Equal(t, PrepareReviewContextArgs{OwnerID: "owner", ProgressID: wantID}, args)
		require.NotNil(t, params[i].InsertOpts)
		assert.Equal(t, Queue, params[i].InsertOpts.Queue)
		assert.Equal(t, maxPreparationAttempts, params[i].InsertOpts.MaxAttempts)
		assert.True(t, params[i].InsertOpts.UniqueOpts.ByArgs)
		assert.Equal(t, reviewContextUniqueStates, params[i].InsertOpts.UniqueOpts.ByState)
	}
}

func TestEnqueueReviewContextPreparationQueuesAllNeededWordsInOneTransaction(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	store := &planStore{progress: []domain.StudyProgress{
		enqueueWord("p1", now.Add(time.Hour)),
		enqueueWord("p2", now.Add(2*time.Hour)),
		enqueueWord("p3", now.Add(-time.Hour)),
	}}
	service, client := newPlanner(t, store)
	service.WithReviewContexts(true)

	require.NoError(t, service.EnqueueReviewContextPreparation(t.Context(), "owner", "de"))

	require.Len(t, store.txs, 1, "one transaction queues every word")
	assert.Equal(t, 1, store.txs[0].commits)
	assert.Zero(t, store.txs[0].rollbacks)
	assertReviewContextBatch(t, client, "p1", "p2", "p3")
}

func TestPlanReviewContextsQueuesOnlyTheFirstLimitNeededWordsInOrder(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	words := []domain.StudyProgress{
		enqueueWord("p1", now.Add(time.Hour)),
		enqueueWord("p2", now.Add(time.Hour)),
		enqueueWord("p3", now.Add(time.Hour)),
		enqueueWord("p4", now.Add(time.Hour)),
	}
	store := &planStore{progress: words}
	service, client := newPlanner(t, store)
	service.WithReviewContexts(true)

	require.NoError(t, service.PlanReviewContexts(t.Context(), "owner", "de", words, 2))

	require.Len(t, store.txs, 1, "one transaction queues the chosen words")
	assert.Equal(t, 1, store.txs[0].commits)
	assertReviewContextBatch(t, client, "p1", "p2")
}

func TestPlanReviewContextsSkipsWordsThatNeedNoContextKeepingOrder(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	words := []domain.StudyProgress{
		enqueueWord("p1", now.Add(time.Hour)),
		enqueueWord("ready", now.Add(time.Hour)),
		enqueueWord("p2", now.Add(time.Hour)),
	}
	store := &planStore{
		contexts: []domain.ReviewContext{{ID: "c1", ProgressID: "ready", Agreement: domain.LearnedMeaningAgrees}},
	}
	service, client := newPlanner(t, store)
	service.WithReviewContexts(true)

	require.NoError(t, service.PlanReviewContexts(t.Context(), "owner", "de", words, 5))

	assertReviewContextBatch(t, client, "p1", "p2")
}

func TestPlanReviewContextsQueuesNothingForNoWordsOrNoLimit(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	word := enqueueWord("p1", now.Add(time.Hour))
	store := &planStore{progress: []domain.StudyProgress{word}}
	service, client := newPlanner(t, store)
	service.WithReviewContexts(true)

	require.NoError(t, service.PlanReviewContexts(t.Context(), "owner", "de", nil, 1))
	require.NoError(t, service.PlanReviewContexts(t.Context(), "owner", "de", []domain.StudyProgress{word}, 0))
	require.NoError(t, service.PlanReviewContexts(t.Context(), "owner", "de", []domain.StudyProgress{word}, -1))

	assert.Empty(t, store.txs)
	assert.Empty(t, client.insertMany)
}

func TestReviewContextEnqueueOpensNoTransactionWhenNoWordNeedsAContext(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	progress := []domain.StudyProgress{enqueueWord("p1", now.Add(time.Hour))}
	store := &planStore{
		progress: progress,
		contexts: []domain.ReviewContext{{ID: "c1", ProgressID: "p1", Agreement: domain.LearnedMeaningAgrees}},
	}
	service, client := newPlanner(t, store)
	service.WithReviewContexts(true)

	require.NoError(t, service.EnqueueReviewContextPreparation(t.Context(), "owner", "de"))
	assert.Empty(t, store.txs, "a word with a ready context opens no transaction")
	require.NoError(t, service.PlanReviewContexts(t.Context(), "owner", "de", progress, 1))
	assert.Empty(t, store.txs)
	assert.Empty(t, client.insertMany)

	exhausted := &planStore{
		progress:        progress,
		scans:           []domain.ReviewContextScan{{ProgressID: "p1", ExhaustedAt: now}},
		corpusChangedAt: now.Add(-2 * domain.ReviewContextCorpusChangeMargin),
	}
	exhaustedService, exhaustedClient := newPlanner(t, exhausted)
	exhaustedService.WithReviewContexts(true)
	require.NoError(t, exhaustedService.EnqueueReviewContextPreparation(t.Context(), "owner", "de"))
	assert.Empty(t, exhausted.txs, "an exhausting scan leaves nothing to queue")
	assert.Empty(t, exhaustedClient.insertMany)
}

func TestReviewContextEnqueueReturnsTransactionErrors(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	words := []domain.StudyProgress{enqueueWord("p1", now.Add(time.Hour))}
	failure := errors.New("database down")

	t.Run("begin failure", func(t *testing.T) {
		t.Parallel()
		store := &planStore{progress: words, beginErr: failure}
		service, client := newPlanner(t, store)
		service.WithReviewContexts(true)

		err := service.EnqueueReviewContextPreparation(t.Context(), "owner", "de")
		require.ErrorIs(t, err, failure)
		assert.Empty(t, store.txs)
		assert.Empty(t, client.insertMany)
	})
	t.Run("insert failure rolls back", func(t *testing.T) {
		t.Parallel()
		store := &planStore{progress: words}
		service, client := newPlanner(t, store)
		service.WithReviewContexts(true)
		client.insertManyErr = failure

		err := service.EnqueueReviewContextPreparation(t.Context(), "owner", "de")
		require.ErrorIs(t, err, failure)
		require.ErrorContains(t, err, "enqueue study review context preparation")
		require.Len(t, store.txs, 1)
		assert.Zero(t, store.txs[0].commits)
		assert.Equal(t, 1, store.txs[0].rollbacks)
	})
	t.Run("commit failure is returned", func(t *testing.T) {
		t.Parallel()
		store := &planStore{progress: words, commitErr: failure}
		service, _ := newPlanner(t, store)
		service.WithReviewContexts(true)

		err := service.EnqueueReviewContextPreparation(t.Context(), "owner", "de")
		require.ErrorIs(t, err, failure)
		require.Len(t, store.txs, 1)
		assert.Equal(t, 1, store.txs[0].commits, "the attempted commit is recorded")
	})
	t.Run("planning propagates the enqueue failure", func(t *testing.T) {
		t.Parallel()
		store := &planStore{}
		service, client := newPlanner(t, store)
		service.WithReviewContexts(true)
		client.insertManyErr = failure

		require.ErrorIs(t, service.PlanReviewContexts(t.Context(), "owner", "de", words, 1), failure)
	})
}

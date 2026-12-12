//go:build integration

package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// waitingStudyStates mirrors the planner's states for a job that has not
// started.
var waitingStudyStates = []string{"available", "pending", "retryable", "scheduled"}

// The planner's lock is taken on the caller's transaction and released with it,
// on the learner and language key the planner uses (ADR 0010, issue #3785).
func TestStudyPlannerLockHoldsTheLearnerAndLanguageKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newDirectPostgresHarness(t)
	kind := (study.PlanPreparationArgs{}).Kind()
	key := h.owner + ":de"

	tx, err := h.store.Pool().Begin(ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), tx) })
	require.NoError(t, h.store.LockStudyPlannerTriggerTx(ctx, tx, kind, key))

	contender, err := h.store.Pool().Begin(ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), contender) })
	var locked bool
	require.NoError(t, contender.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1::text, 0))`, key).Scan(&locked))
	assert.False(t, locked, "the planner's transaction holds the key until it ends")
	require.NoError(t, contender.Rollback(ctx))

	require.NoError(t, tx.Rollback(ctx))

	after, err := h.store.Pool().Begin(ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), after) })
	require.NoError(t, after.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1::text, 0))`, key).Scan(&locked))
	assert.True(t, locked, "the lock releases with the transaction that took it")
	require.NoError(t, after.Rollback(ctx))
}

// The existence check matches the job kind, its waiting state and its learner
// and language arguments, so only a plan that has not started absorbs a
// coalesced trigger (issue #3785).
func TestWaitingStudyJobSeesOnlyAPlanThatHasNotStarted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newDirectPostgresHarness(t)
	kind := (study.PlanPreparationArgs{}).Kind()

	tx, err := h.store.Pool().Begin(ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), tx) })
	require.NoError(t, study.EnqueueCoalescedPlanningTx(ctx, h.store, tx, h.owner, "de", time.Now))
	require.NoError(t, tx.Commit(ctx))

	check, err := h.store.Pool().Begin(ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), check) })
	waiting, err := h.store.WaitingStudyJobTx(ctx, check, kind, waitingStudyStates, h.owner, "de")
	require.NoError(t, err)
	assert.True(t, waiting, "a plan that has not started is waiting")

	waiting, err = h.store.WaitingStudyJobTx(ctx, check, kind, waitingStudyStates, h.other, "de")
	require.NoError(t, err)
	assert.False(t, waiting, "another learner's plan does not absorb this learner's trigger")

	waiting, err = h.store.WaitingStudyJobTx(ctx, check, kind, waitingStudyStates, h.owner, "it")
	require.NoError(t, err)
	assert.False(t, waiting, "another language's plan does not absorb this language's trigger")
	require.NoError(t, check.Rollback(ctx))

	_, err = h.store.Pool().Exec(ctx, `UPDATE river_job SET state = 'running'
		WHERE kind = $1 AND args->>'owner_id' = $2 AND args->>'language' = $3`, kind, h.owner, "de")
	require.NoError(t, err)

	started, err := h.store.Pool().Begin(ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), started) })
	waiting, err = h.store.WaitingStudyJobTx(ctx, started, kind, waitingStudyStates, h.owner, "de")
	require.NoError(t, err)
	assert.False(t, waiting, "a plan that has started has already read the stream")
	require.NoError(t, started.Rollback(ctx))
}

// A database failure taking the lock is reported, never mistaken for a lock
// taken (issue #3785).
func TestStudyPlannerLockReportsADatabaseError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newDirectPostgresHarness(t)
	tx, err := h.store.Pool().Begin(ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), tx) })
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.Error(t, h.store.LockStudyPlannerTriggerTx(cancelled, tx, "study_plan", "key"))
	require.NoError(t, tx.Rollback(ctx))
}

// A database failure checking for a waiting job is reported, never mistaken for
// no job waiting (issue #3785).
func TestWaitingStudyJobReportsADatabaseError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newDirectPostgresHarness(t)
	tx, err := h.store.Pool().Begin(ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), tx) })
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = h.store.WaitingStudyJobTx(cancelled, tx, "study_plan", waitingStudyStates, h.owner, "de")
	require.Error(t, err)
	require.NoError(t, tx.Rollback(ctx))
}

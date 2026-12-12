//go:build integration

package persistence_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// classicalLockHeld reports whether a fresh transaction can take the advisory
// lock for key and salt. Each contender rolls back before it returns, so the
// probe never keeps the lock.
func classicalLockHeld(t *testing.T, h *postgresHarness, key string, salt int64) bool {
	t.Helper()
	ctx := context.Background()
	contender, err := h.store.Pool().Begin(ctx)
	require.NoError(t, err)
	var locked bool
	require.NoError(t, contender.QueryRow(ctx,
		`SELECT pg_try_advisory_xact_lock(hashtextextended($1::text, $2::bigint))`, key, salt).Scan(&locked))
	require.NoError(t, contender.Rollback(ctx))
	return locked
}

// The preparation submission lock holds exactly the learner and Book key with
// the salt the retired inline statement used, on the caller's transaction
// (issue #3780).
func TestClassicalPreparationLockHoldsTheOwnerAndBookKey(t *testing.T) {
	t.Parallel()
	h := newDirectPostgresHarness(t)
	book := uuid.NewString()
	key := h.owner + ":" + book

	tx, err := h.store.Pool().Begin(h.ctx)
	require.NoError(t, err)
	require.NoError(t, h.store.LockClassicalPreparationTx(h.ctx, tx, h.owner, book))
	assert.False(t, classicalLockHeld(t, h, key, 471), "the submitting transaction holds the key until it ends")
	assert.True(t, classicalLockHeld(t, h, h.owner+":"+uuid.NewString(), 471), "another Book's submission is not serialized by this one")
	assert.True(t, classicalLockHeld(t, h, h.other+":"+book, 471), "another learner's submission is not serialized by this one")
	require.NoError(t, tx.Rollback(h.ctx))
	assert.True(t, classicalLockHeld(t, h, key, 471), "the lock releases with the transaction that took it")
}

// The generation submission lock holds exactly the learner and Book key with
// the salt the retired inline statement used, and is independent of the
// preparation lock (issue #3780).
func TestClassicalGenerationLockHoldsTheOwnerAndBookKey(t *testing.T) {
	t.Parallel()
	h := newDirectPostgresHarness(t)
	book := uuid.NewString()
	key := h.owner + ":" + book

	tx, err := h.store.Pool().Begin(h.ctx)
	require.NoError(t, err)
	require.NoError(t, h.store.LockClassicalGenerationTx(h.ctx, tx, h.owner, book))
	assert.False(t, classicalLockHeld(t, h, key, 472), "the submitting transaction holds the key until it ends")
	assert.True(t, classicalLockHeld(t, h, h.owner+":"+uuid.NewString(), 472), "another Book's submission is not serialized by this one")
	assert.True(t, classicalLockHeld(t, h, h.other+":"+book, 472), "another learner's submission is not serialized by this one")
	assert.True(t, classicalLockHeld(t, h, key, 471), "generation does not take the preparation submission's lock")
	require.NoError(t, tx.Rollback(h.ctx))
	assert.True(t, classicalLockHeld(t, h, key, 472), "the lock releases with the transaction that took it")
}

// A database failure taking a submission lock is reported, never mistaken for a
// lock taken (issue #3780).
func TestClassicalSubmissionLocksReportADatabaseError(t *testing.T) {
	t.Parallel()
	h := newDirectPostgresHarness(t)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	preparationTx, err := h.store.Pool().Begin(context.Background())
	require.NoError(t, err)
	require.Error(t, h.store.LockClassicalPreparationTx(cancelled, preparationTx, h.owner, uuid.NewString()))
	require.NoError(t, preparationTx.Rollback(context.Background()))

	generationTx, err := h.store.Pool().Begin(context.Background())
	require.NoError(t, err)
	require.Error(t, h.store.LockClassicalGenerationTx(cancelled, generationTx, h.owner, uuid.NewString()))
	require.NoError(t, generationTx.Rollback(context.Background()))
}

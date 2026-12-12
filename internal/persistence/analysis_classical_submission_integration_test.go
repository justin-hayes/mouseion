//go:build integration

package persistence_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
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
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), contender) })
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
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), tx) })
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
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), tx) })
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
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), preparationTx) })
	require.Error(t, h.store.LockClassicalPreparationTx(cancelled, preparationTx, h.owner, uuid.NewString()))
	require.NoError(t, preparationTx.Rollback(context.Background()))

	generationTx, err := h.store.Pool().Begin(context.Background())
	require.NoError(t, err)
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), generationTx) })
	require.Error(t, h.store.LockClassicalGenerationTx(cancelled, generationTx, h.owner, uuid.NewString()))
	require.NoError(t, generationTx.Rollback(context.Background()))
}

// The generation eligibility check reads the Book's Reading unit on the
// caller's transaction, and reports a Book without one or another learner's
// Book as ineligible, so publication queues nothing for them (issue #3780).
func TestClassicalGenerationBookHasReadingUnit(t *testing.T) {
	t.Parallel()
	h := newDirectPostgresHarness(t)
	ctx := context.Background()
	registration, err := h.store.RegisterReadingUnitBook(ctx, h.owner, domain.ReadingUnitDefinition{
		Key:                   "example-anabasis-1",
		Language:              "grc",
		WorkTitle:             "Anabasis",
		WorkAuthor:            "Xenophon",
		EditionLabel:          "Marchant 1904",
		CitationStart:         "1.1.1",
		CitationEnd:           "1.10.19",
		SourceFileName:        "example.conllu",
		SourceFileSize:        7438037,
		SourceFileSHA256:      "c51bba2df6e80e2eb8dd2543d00cf6d6e6b8c65cc9ed03c7d27176fed063eb61",
		InterpretationVersion: "oga-agdt-upos/5",
	})
	require.NoError(t, err)

	tx, err := h.store.Pool().Begin(ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), tx) })
	hasUnit, err := h.store.ClassicalGenerationBookHasReadingUnitTx(ctx, tx, h.owner, registration.BookID)
	require.NoError(t, err)
	assert.True(t, hasUnit, "a Book with a Reading unit has a cut to generate from")

	hasUnit, err = h.store.ClassicalGenerationBookHasReadingUnitTx(ctx, tx, h.owner, uuid.NewString())
	require.NoError(t, err)
	assert.False(t, hasUnit, "a Book with no Reading unit queues nothing")

	hasUnit, err = h.store.ClassicalGenerationBookHasReadingUnitTx(ctx, tx, h.other, registration.BookID)
	require.NoError(t, err)
	assert.False(t, hasUnit, "another learner's Reading unit does not qualify")
	require.NoError(t, tx.Rollback(ctx))

	errorTx, err := h.store.Pool().Begin(ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "transaction rollback", func() error { return txcleanup.Rollback(context.Background(), errorTx) })
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = h.store.ClassicalGenerationBookHasReadingUnitTx(cancelled, errorTx, h.owner, registration.BookID)
	require.Error(t, err, "a database failure is reported, never mistaken for an ineligible Book")
	require.NoError(t, errorTx.Rollback(ctx))
}

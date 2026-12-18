//go:build integration

package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOnboardingEreaderStepSkipIsStoredPerLearnerAndPermanent(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	hash := testutil.PasswordHash("password-123")
	alice, err := store.CreateUserWithPassword(ctx, "alice", hash)
	require.NoError(t, err)
	bob, err := store.CreateUserWithPassword(ctx, "bob", hash)
	require.NoError(t, err)

	skipped, err := store.OnboardingEreaderStepSkipped(ctx, alice.ID)
	require.NoError(t, err)
	assert.False(t, skipped, "no learner has skipped the step by default")

	first := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	require.NoError(t, store.SkipOnboardingEreaderStep(ctx, alice.ID, first))
	require.NoError(t, store.SkipOnboardingEreaderStep(ctx, alice.ID, first.Add(time.Hour)), "skipping again is harmless")

	skipped, err = store.OnboardingEreaderStepSkipped(ctx, alice.ID)
	require.NoError(t, err)
	assert.True(t, skipped)
	skipped, err = store.OnboardingEreaderStepSkipped(ctx, bob.ID)
	require.NoError(t, err)
	assert.False(t, skipped, "another learner's checklist is unaffected")

	var at time.Time
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT ereader_step_skipped_at FROM users WHERE id = $1`, alice.ID).Scan(&at))
	assert.True(t, first.Equal(at), "the first skip is kept")

	require.ErrorIs(t, store.SkipOnboardingEreaderStep(ctx, "00000000-0000-0000-0000-000000000000", first), persistence.ErrNotFound)
}

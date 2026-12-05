package fixtures

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/domain"
)

func TestFixtureOnboardingEreaderSkipIsTheFixtureLearnersOnly(t *testing.T) {
	ctx := t.Context()
	store := NewStore()

	skipped, err := store.OnboardingEreaderStepSkipped(ctx, OwnerID)
	require.NoError(t, err)
	assert.False(t, skipped, "the fixture learner starts with the e-reader step not skipped")

	require.NoError(t, store.SkipOnboardingEreaderStep(ctx, OwnerID, time.Now()))
	skipped, err = store.OnboardingEreaderStepSkipped(ctx, OwnerID)
	require.NoError(t, err)
	assert.True(t, skipped)

	_, err = store.OnboardingEreaderStepSkipped(ctx, "other-owner")
	require.ErrorIs(t, err, domain.ErrNotFound)
	require.ErrorIs(t, store.SkipOnboardingEreaderStep(ctx, "other-owner", time.Now()), domain.ErrNotFound)
}

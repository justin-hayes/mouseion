package webapp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandlerUsesInjectedClock(t *testing.T) {
	t.Parallel()
	current := time.Date(2026, 3, 1, 4, 0, 0, 0, time.UTC)
	injected := New(Services{Clock: func() time.Time { return current }})
	assert.Equal(t, current, injected.now())
	current = current.Add(time.Hour)
	assert.Equal(t, current, injected.now())
}

// NewWithError rejects a web app configured without a clock instead of
// silently falling back to the wall clock.
func TestNewWithErrorRequiresAClock(t *testing.T) {
	t.Parallel()

	_, err := NewWithError(Services{})
	require.ErrorContains(t, err, "Clock is required")
}

func TestHandlerActivityClockDefaultsToTheClock(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 3, 1, 4, 0, 0, 0, time.UTC)

	t.Run("defaults to the one production clock", func(t *testing.T) {
		defaulted := New(Services{Clock: func() time.Time { return now }})
		require.Equal(t, now, defaulted.activityNow())
	})

	t.Run("can be pinned separately", func(t *testing.T) {
		pinned := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
		separate := New(Services{Clock: func() time.Time { return now }, ActivityClock: func() time.Time { return pinned }})
		require.Equal(t, now, separate.now())
		require.Equal(t, pinned, separate.activityNow())
	})
}

package webapp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestHandlerUsesInjectedClockAndDefaultsToRealClock(t *testing.T) {
	t.Parallel()
	current := time.Date(2026, 3, 1, 4, 0, 0, 0, time.UTC)
	injected := New(Services{Clock: func() time.Time { return current }})
	assert.Equal(t, current, injected.now())
	current = current.Add(time.Hour)
	assert.Equal(t, current, injected.now())

	before := time.Now()
	defaulted := New(Services{})
	assert.False(t, defaulted.now().Before(before))
}

func TestHandlerActivityClockDefaultsToTheClock(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 3, 1, 4, 0, 0, 0, time.UTC)
	defaulted := New(Services{Clock: func() time.Time { return now }})
	assert.Equal(t, now, defaulted.activityNow(), "Activity reads the one production clock")

	pinned := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	separate := New(Services{Clock: func() time.Time { return now }, ActivityClock: func() time.Time { return pinned }})
	assert.Equal(t, now, separate.now())
	assert.Equal(t, pinned, separate.activityNow(), "the fixture server can pin Activity alone")
}

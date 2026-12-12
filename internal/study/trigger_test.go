package study

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A planner trigger is stamped with the service clock and still differs from
// one generated in the same instant: River coalesces jobs by their arguments,
// so a shared identifier would let a running plan absorb a publication that it
// may already have read the stream before (ADR 0010).
func TestPlannerTriggersAreStampedWithTheServiceClock(t *testing.T) {
	t.Parallel()
	fixed := time.Date(2026, time.March, 4, 5, 6, 7, 123456789, time.UTC)
	clock := func() time.Time { return fixed }

	first := uniqueTrigger(clock)
	second := uniqueTrigger(clock)

	stamp := strconv.FormatInt(fixed.UnixNano(), 10) + "-"
	later := uniqueTrigger(func() time.Time { return fixed.Add(time.Second) })
	laterStamp := strconv.FormatInt(fixed.Add(time.Second).UnixNano(), 10) + "-"

	t.Run("the trigger is stamped with the clock's time", func(t *testing.T) {
		t.Parallel()
		require.True(t, strings.HasPrefix(first, stamp))
	})
	t.Run("every trigger is stamped with the clock's time", func(t *testing.T) {
		t.Parallel()
		require.True(t, strings.HasPrefix(second, stamp))
	})
	t.Run("two triggers at the same instant still differ", func(t *testing.T) {
		t.Parallel()
		require.NotEqual(t, first, second)
	})
	t.Run("a later clock reading stamps a later trigger", func(t *testing.T) {
		t.Parallel()
		require.True(t, strings.HasPrefix(later, laterStamp))
	})
}

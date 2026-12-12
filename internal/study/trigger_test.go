package study

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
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
	assert.True(t, strings.HasPrefix(first, stamp), "the trigger is stamped with the clock's time")
	assert.True(t, strings.HasPrefix(second, stamp), "every trigger is stamped with the clock's time")
	assert.NotEqual(t, first, second, "two triggers at the same instant still differ")

	later := uniqueTrigger(func() time.Time { return fixed.Add(time.Second) })
	laterStamp := strconv.FormatInt(fixed.Add(time.Second).UnixNano(), 10) + "-"
	assert.True(t, strings.HasPrefix(later, laterStamp), "a later clock reading stamps a later trigger")
}

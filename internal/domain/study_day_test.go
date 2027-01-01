package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestStudyDayShownBefore(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

	assert.True(t, StudyDayShownBefore("2026-11-24", now), "the day before is before")
	assert.False(t, StudyDayShownBefore("2026-11-25", now), "the same day is not before")
	assert.False(t, StudyDayShownBefore("2026-11-26", now), "a future day is not before")
	assert.False(t, StudyDayShownBefore("", now), "a missing day is not before")
	assert.False(t, StudyDayShownBefore("2026-11-xx", now), "a malformed day is not before")
	assert.False(t, StudyDayShownBefore("2026-11-24T00:00:00Z", now), "a timestamp is not a day")

	beforeFive := time.Date(2026, 11, 26, 4, 59, 0, 0, StudyLocation()) // still the 25th Study day
	assert.True(t, StudyDayShownBefore("2026-11-24", beforeFive))
	assert.False(t, StudyDayShownBefore("2026-11-25", beforeFive))
	atFive := time.Date(2026, 11, 26, 5, 0, 0, 0, StudyLocation()) // the 26th Study day
	assert.True(t, StudyDayShownBefore("2026-11-25", atFive))
}

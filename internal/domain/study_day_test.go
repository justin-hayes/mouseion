package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStudyDayShownBefore(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	beforeFive := time.Date(2026, 11, 26, 4, 59, 0, 0, StudyLocation()) // still the 25th Study day
	atFive := time.Date(2026, 11, 26, 5, 0, 0, 0, StudyLocation())      // the 26th Study day

	cases := []struct {
		name  string
		shown string
		now   time.Time
		want  bool
	}{
		{name: "the day before is before", shown: "2026-11-24", now: now, want: true},
		{name: "the same day is not before", shown: "2026-11-25", now: now},
		{name: "a future day is not before", shown: "2026-11-26", now: now},
		{name: "a missing day is not before", shown: "", now: now},
		{name: "a malformed day is not before", shown: "2026-11-xx", now: now},
		{name: "a timestamp is not a day", shown: "2026-11-24T00:00:00Z", now: now},
		{name: "the day before is before, before 05:00", shown: "2026-11-24", now: beforeFive, want: true},
		{name: "the same day is not before, before 05:00", shown: "2026-11-25", now: beforeFive},
		{name: "the day before is before, at 05:00", shown: "2026-11-25", now: atFive, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, StudyDayShownBefore(tc.shown, tc.now))
		})
	}
}

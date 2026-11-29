package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestReadingDay(t *testing.T) {
	berlin := func(y int, m time.Month, d, h, minute int) time.Time {
		return time.Date(y, m, d, h, minute, 0, 0, studyLocation)
	}
	tests := []struct {
		name  string
		start time.Time
		want  string
	}{
		{"just before 05:00 belongs to the day before", berlin(2026, time.March, 10, 4, 59), "2026-03-09"},
		{"05:00 starts the day", berlin(2026, time.March, 10, 5, 0), "2026-03-10"},
		{"just after 05:00", berlin(2026, time.March, 10, 5, 1), "2026-03-10"},
		{"late evening", berlin(2026, time.March, 10, 23, 59), "2026-03-10"},
		{"just after midnight", berlin(2026, time.March, 11, 0, 1), "2026-03-10"},
		{"UTC instant is read in Berlin", time.Date(2026, time.July, 1, 2, 59, 0, 0, time.UTC), "2026-06-30"},
		{"UTC instant at 05:00 Berlin summer time", time.Date(2026, time.July, 1, 3, 0, 0, 0, time.UTC), "2026-07-01"},
		{"before 05:00 on the spring-forward day", berlin(2026, time.March, 29, 4, 30), "2026-03-28"},
		{"after 05:00 on the spring-forward day", berlin(2026, time.March, 29, 5, 30), "2026-03-29"},
		{"03:30 after the clocks went forward", time.Date(2026, time.March, 29, 1, 30, 0, 0, time.UTC), "2026-03-28"},
		{"before 05:00 on the fall-back day", berlin(2026, time.October, 25, 4, 30), "2026-10-24"},
		{"after 05:00 on the fall-back day", berlin(2026, time.October, 25, 5, 30), "2026-10-25"},
		{"the repeated hour on the fall-back day", time.Date(2026, time.October, 25, 1, 30, 0, 0, time.UTC), "2026-10-24"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ReadingDay(tt.start))
		})
	}
}

func TestReadingDayCountsAVisitForTheDayItStarted(t *testing.T) {
	start := time.Date(2026, time.March, 10, 4, 50, 0, 0, studyLocation)
	visit := PageVisit{Start: start, Duration: 1200}
	end := start.Add(time.Duration(visit.Duration) * time.Second)

	assert.Equal(t, "2026-03-09", ReadingDay(visit.Start))
	assert.Equal(t, "2026-03-10", ReadingDay(end), "the visit ends in the next Reading day")
}

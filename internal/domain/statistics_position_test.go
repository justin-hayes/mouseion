package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func berlinTime(day, hour int) time.Time {
	return time.Date(2026, time.March, day, hour, 0, 0, 0, studyLocation)
}

func TestStatisticsPositionsTakeEachReadingDaysLastVisit(t *testing.T) {
	visits := []PageVisit{
		{Digest: "d", DeviceID: "phone", Page: 50, TotalPages: 100, Start: berlinTime(10, 21), Duration: 60},
		{Digest: "d", DeviceID: "reader", Page: 12, TotalPages: 100, Start: berlinTime(10, 8), Duration: 30},
		{Digest: "d", DeviceID: "reader", Page: 51, TotalPages: 100, Start: berlinTime(11, 2), Duration: 45},
		{Digest: "d", DeviceID: "reader", Page: 60, TotalPages: 100, Start: berlinTime(11, 6), Duration: 90},
	}

	got := StatisticsPositions(visits)

	require.Len(t, got, 2)
	t.Run("02:00 still belongs to the 10th, and its visit is the day's last", func(t *testing.T) {
		assert.Equal(t, StatisticsPosition{Day: "2026-03-10", DeviceID: "reader", Fraction: 0.51, RecordedAt: berlinTime(11, 2).Add(45 * time.Second)}, got[0])
	})
	t.Run("06:00 begins the 11th", func(t *testing.T) {
		assert.Equal(t, StatisticsPosition{Day: "2026-03-11", DeviceID: "reader", Fraction: 0.6, RecordedAt: berlinTime(11, 6).Add(90 * time.Second)}, got[1])
	})
}

func TestStatisticsPositionsKeepThe0500BoundaryAcrossDaylightSavingChanges(t *testing.T) {
	tests := []struct {
		name string
		at   time.Time
		want string
	}{
		{"before the spring change, 04:59 is still the day before", time.Date(2026, time.March, 29, 4, 59, 0, 0, studyLocation), "2026-03-28"},
		{"on the spring change day, 05:00 begins the day", time.Date(2026, time.March, 29, 5, 0, 0, 0, studyLocation), "2026-03-29"},
		{"the hour skipped by the spring change is still the day before", time.Date(2026, time.March, 29, 3, 30, 0, 0, studyLocation), "2026-03-28"},
		{"on the autumn change day, 04:59 is still the day before", time.Date(2026, time.October, 25, 4, 59, 0, 0, studyLocation), "2026-10-24"},
		{"on the autumn change day, 05:00 begins the day", time.Date(2026, time.October, 25, 5, 0, 0, 0, studyLocation), "2026-10-25"},
		{"the repeated hour of the autumn change is still the day before", time.Date(2026, time.October, 25, 1, 30, 0, 0, time.UTC), "2026-10-24"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := StatisticsPositions([]PageVisit{{Page: 1, TotalPages: 10, Start: tt.at, Duration: 1}})
			require.Len(t, got, 1)
			assert.Equal(t, tt.want, got[0].Day)
		})
	}
}

func TestStatisticsPositionsBreakAStartTieByPage(t *testing.T) {
	start := berlinTime(10, 9)
	visits := []PageVisit{
		{Page: 7, TotalPages: 10, Start: start, Duration: 5, DeviceID: "a"},
		{Page: 9, TotalPages: 10, Start: start, Duration: 5, DeviceID: "b"},
		{Page: 8, TotalPages: 10, Start: start, Duration: 5, DeviceID: "c"},
	}

	got := StatisticsPositions(visits)

	require.Len(t, got, 1)
	t.Run("the highest page wins the tie", func(t *testing.T) {
		assert.InDelta(t, 0.9, got[0].Fraction, 1e-9)
	})
	t.Run("its Device is kept", func(t *testing.T) {
		assert.Equal(t, "b", got[0].DeviceID)
	})
}

func TestStatisticsPositionFractionIsRoundedToSixDecimalsAndClamped(t *testing.T) {
	tests := []struct {
		name           string
		page, of       int
		wantMillionths int64
	}{
		{"rounds up", 2, 3, 666667},
		{"rounds down", 1, 3, 333333},
		{"last page", 10, 10, 1000000},
		{"past the end", 12, 10, 1000000},
		{"first page", 1, 1000000, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := StatisticsPositions([]PageVisit{{Page: tt.page, TotalPages: tt.of, Start: berlinTime(10, 9), Duration: 1}})
			require.Len(t, got, 1)
			assert.Equal(t, tt.wantMillionths, int64(got[0].Fraction*1e6+0.5))
		})
	}
}

func TestStatisticsPositionsUseTheLastVisitsPageCount(t *testing.T) {
	visits := []PageVisit{
		{Page: 90, TotalPages: 100, Start: berlinTime(10, 9), Duration: 10},
		{Page: 30, TotalPages: 200, Start: berlinTime(10, 10), Duration: 10},
	}

	got := StatisticsPositions(visits)

	require.Len(t, got, 1)
	assert.InDelta(t, 0.15, got[0].Fraction, 1e-9, "the layout changed, so the later page count applies")
}

func TestStatisticsPositionsOfNoVisitsAreNone(t *testing.T) {
	assert.Empty(t, StatisticsPositions(nil))
}

func TestTouchedReadingDaysAreDistinctAndOrderedByDigestThenDay(t *testing.T) {
	visits := []PageVisit{
		{Digest: "b", Start: berlinTime(11, 9)},
		{Digest: "a", Start: berlinTime(11, 9)},
		{Digest: "a", Start: berlinTime(11, 10)},
		{Digest: "a", Start: berlinTime(10, 9)},
		{Digest: "a", Start: berlinTime(11, 2)},
	}

	assert.Equal(t, []DigestDay{{"a", "2026-03-10"}, {"a", "2026-03-11"}, {"b", "2026-03-11"}}, TouchedReadingDays(visits))
}

package domain

import (
	"math"
	"slices"
	"strings"
	"time"
)

// StatisticsPosition is the Position report one Reading day's Page visits of a
// Document digest make: where the reader ended the day. It replaces the day's
// earlier report whenever more of the day's visits arrive.
type StatisticsPosition struct {
	// Day is the Reading day, as YYYY-MM-DD.
	Day string
	// DeviceID is the Mouseion Device that sent the day's last visit.
	DeviceID string
	// Fraction is the last visit's page over its page count, rounded to six
	// decimals and held within 0 to 1.
	Fraction float64
	// RecordedAt is when the day's last visit ended.
	RecordedAt time.Time
}

// StatisticsPositions groups the digest's Page visits by Reading day and
// returns each day's position, oldest day first. A day's last visit is the one
// with the latest start, the greater page winning a tie; its fraction uses its
// own page count, so a layout that changed during the day does not mix counts.
func StatisticsPositions(visits []PageVisit) []StatisticsPosition {
	last := map[string]PageVisit{}
	for _, v := range visits {
		day := ReadingDay(v.Start)
		if current, ok := last[day]; !ok || visitFollows(v, current) {
			last[day] = v
		}
	}
	positions := make([]StatisticsPosition, 0, len(last))
	for day, v := range last {
		positions = append(positions, StatisticsPosition{
			Day: day, DeviceID: v.DeviceID, Fraction: visitFraction(v),
			RecordedAt: v.Start.Add(time.Duration(v.Duration) * time.Second),
		})
	}
	slices.SortFunc(positions, func(a, b StatisticsPosition) int { return strings.Compare(a.Day, b.Day) })
	return positions
}

func visitFollows(v, than PageVisit) bool {
	if !v.Start.Equal(than.Start) {
		return v.Start.After(than.Start)
	}
	return v.Page > than.Page
}

func visitFraction(v PageVisit) float64 {
	fraction := math.Round(float64(v.Page)/float64(v.TotalPages)*1e6) / 1e6
	return math.Min(1, math.Max(0, fraction))
}

// DigestDay names a Reading day of one Document digest.
type DigestDay struct {
	Digest string
	// Day is the Reading day, as YYYY-MM-DD.
	Day string
}

// TouchedReadingDays are the distinct Reading days of the digests the visits
// start in, in digest then day order, so every writer takes its locks alike.
func TouchedReadingDays(visits []PageVisit) []DigestDay {
	var days []DigestDay
	for _, v := range visits {
		day := DigestDay{Digest: v.Digest, Day: ReadingDay(v.Start)}
		if !slices.Contains(days, day) {
			days = append(days, day)
		}
	}
	slices.SortFunc(days, func(a, b DigestDay) int {
		return strings.Compare(a.Digest+" "+a.Day, b.Digest+" "+b.Day)
	})
	return days
}

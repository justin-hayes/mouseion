package domain

import "time"

// ReadingTime is the sum of the Page visits' durations: the time spent reading,
// not KOReader's per-book total, which caps each distinct page at 120 seconds.
func ReadingTime(visits []PageVisit) time.Duration {
	var total time.Duration
	for _, v := range visits {
		total += time.Duration(v.Duration) * time.Second
	}
	return total
}

// BookReadingTime is a Book's Reading time over its linked digests.
type BookReadingTime struct {
	Total time.Duration
	// Visits is how many Page visits the total sums; zero means the Book has none.
	Visits int
}

// ReadingDay names the Reading day a Page visit that started at start counts
// for, by the Berlin calendar date the day began on, as YYYY-MM-DD. A Reading
// day is a Study day, so it begins at the Study day's hour, and a visit counts
// for the day it started even when it runs past the next day's start.
func ReadingDay(start time.Time) string {
	return StudyDay(start)
}

// ReadingDayTime is the time read on one Reading day.
type ReadingDayTime struct {
	// Day is the Reading day's Berlin calendar date, as YYYY-MM-DD.
	Day   string
	Total time.Duration
}

// BookReadingDays is a Book's Reading days over its linked digests: how many
// days the Book was read, the latest, and one page of the days, newest first.
type BookReadingDays struct {
	// Count is how many Reading days the Book has; zero means it has none.
	Count int
	// Last is the latest Reading day, as YYYY-MM-DD; empty when Count is zero.
	Last string
	// Days is the requested page.
	Days []ReadingDayTime
	// More is true when another page follows.
	More bool
}

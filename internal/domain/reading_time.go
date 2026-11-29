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

package domain

import "time"

// BookOldCopyDevice is one Device Book detail names as reading an older copy
// of a Book: its latest report linked to the Book came after the Book's
// current Library file became current, under a Document digest the Book's
// current content revision does not accept (spec #4295).
type BookOldCopyDevice struct {
	// Name is the Device's name, so the learner knows which Device to update.
	Name string
	// LastReportAt is the time of the Device's latest linked report, under the
	// unaccepted digest that names it: the newest progress sync push or Read
	// span.
	LastReportAt time.Time
	// AnotherFileReadSpans is how many of the Device's Read spans from that
	// same copy (the unaccepted digest of its latest report) are unplaced as
	// another file in the Book's current analysis; 0 without a current
	// analysis.
	AnotherFileReadSpans int
}

// BookOldCopyDevices is the Devices Book detail names as reading an older copy
// of a Book.
type BookOldCopyDevices struct {
	Devices []BookOldCopyDevice
}

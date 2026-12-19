package domain

import "time"

// BookOldCopyDevice is one Device Book detail names as reading an older copy
// of a Book: its latest report linked to the Book came after the current
// Library file became current, under a Document digest the current content
// revision does not accept (spec #4295).
type BookOldCopyDevice struct {
	// Name is the Device's name, so the learner knows which Device to update.
	Name string
	// LastReportAt is the last report under the Device's unaccepted digest:
	// the newest progress sync push or Read span received for it.
	LastReportAt time.Time
	// AnotherFileReadSpans is how many of the Device's Read spans are unplaced
	// as another file in the Book's current analysis.
	AnotherFileReadSpans int
}

// BookOldCopyDevices is the Devices Book detail names as reading an older copy
// of a Book.
type BookOldCopyDevices struct {
	Devices []BookOldCopyDevice
}

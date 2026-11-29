package domain

import "time"

// PushThinningWindow is how recent a Device's last report must be for its next
// push to replace it, so a continuous reading session leaves one report.
const PushThinningWindow = 5 * time.Minute

// LatestPositionReport is the part of a Book's latest Position report that
// decides whether a push replaces it.
type LatestPositionReport struct {
	Source PositionSource
	// DeviceID is the Mouseion Device that pushed a progress_sync report, empty
	// for a manual one.
	DeviceID   string
	RecordedAt time.Time
}

// PushReplacesLatestReport reports whether a push from the Mouseion Device at
// the server time replaces the Book's latest report rather than adding one: the
// report came from the same Device's progress sync less than five minutes
// earlier. A manual report, one from another Device, or one a push does not
// follow in time is never replaced.
func PushReplacesLatestReport(latest LatestPositionReport, deviceID string, at time.Time) bool {
	if latest.Source != PositionSourceProgressSync || latest.DeviceID != deviceID {
		return false
	}
	age := at.Sub(latest.RecordedAt)
	return age >= 0 && age < PushThinningWindow
}

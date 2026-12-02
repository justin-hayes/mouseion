package webapp

import (
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// devicePositionName is the Device a device report came from, or a plain
// "a device" when its name is unknown.
func devicePositionName(position *domain.ReadingPosition) string {
	if position.DeviceName == "" {
		return "a device"
	}
	return position.DeviceName
}

// documentLinkDevice is the Device that last pushed a linked digest.
func documentLinkDevice(link domain.BookDocumentLink) string {
	if link.DeviceName == "" {
		return "no push yet"
	}
	return link.DeviceName
}

// documentLinkHow says how a Document link was made.
func documentLinkHow(how domain.LinkHow) string {
	if how == domain.LinkConfirmed {
		return "linked by you"
	}
	return "linked automatically"
}

// positionAge is how long before now a report was recorded: "just now" under a
// minute, then whole minutes, hours or days, and the date after a week. A time
// ahead of now reads as "just now".
func positionAge(recordedAt, now time.Time) string {
	age := now.Sub(recordedAt)
	switch {
	case age < time.Minute:
		return "just now"
	case age < time.Hour:
		return pluralAge(int(age/time.Minute), "minute")
	case age < 24*time.Hour:
		return pluralAge(int(age/time.Hour), "hour")
	case age < 7*24*time.Hour:
		return pluralAge(int(age/(24*time.Hour)), "day")
	}
	return recordedAt.UTC().Format("January 2, 2006")
}

func pluralAge(n int, unit string) string {
	if n == 1 {
		return "1 " + unit + " ago"
	}
	return fmt.Sprintf("%d %ss ago", n, unit)
}

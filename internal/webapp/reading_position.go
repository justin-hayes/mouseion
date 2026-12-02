package webapp

import (
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// needsBookText reports that Book detail should say a Previously read Book
// needs its text: its Reading position is a device report that could show a
// chapter, and the Book has no text to find it in. It is a signal only; every
// other reason a chapter is missing says nothing.
func needsBookText(book domain.MyBook) bool {
	position := book.ReadingPosition
	return position != nil &&
		book.WorkflowBucket() == domain.MyBookBucketRead &&
		book.LatestCompletionSource == domain.ReadingCompletionPreviouslyRead &&
		position.Source == domain.PositionSourceProgressSync &&
		position.ChapterRefusal == domain.ErrChapterNoText
}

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

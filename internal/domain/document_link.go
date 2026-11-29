package domain

import "time"

// LinkHow is how a Document link was made.
type LinkHow string

const (
	// LinkAutomatic: exactly one of the learner's Books carried the digest when
	// KOReader pushed it.
	LinkAutomatic LinkHow = "automatic"
	// LinkConfirmed: the learner made or accepted the link.
	LinkConfirmed LinkHow = "confirmed"
)

// BookDocumentLink is one Document link as the Book it belongs to shows it: the
// Device that last pushed the digest and when. DeviceName is empty and
// LastPushAt zero when no push is stored for the digest.
type BookDocumentLink struct {
	Digest     string
	How        LinkHow
	DeviceName string
	LastPushAt time.Time
	CreatedAt  time.Time
}

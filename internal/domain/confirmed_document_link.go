package domain

import "time"

// ConfirmedDocumentLink is a confirmed Document link as the Devices page lists
// it: the digest, the Book it joins and the Device that last pushed it.
// BookTitle is the Book's own title; DeviceName is empty and LastPushAt zero
// when no push is stored for the digest.
type ConfirmedDocumentLink struct {
	Digest     string
	BookID     string
	BookTitle  string
	DeviceName string
	LastPushAt time.Time
}

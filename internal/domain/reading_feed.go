package domain

import "time"

// ReadingFeedBook is one Book the Reading feed lists: a Reading Book with a
// current Library file.
type ReadingFeedBook struct {
	ID       string
	Title    string
	Author   string
	Language string
	// UpdatedAt is when the current Library file was received.
	UpdatedAt time.Time
	// Size is the current Library file's length in bytes.
	Size int64
	// HasCover is whether the Book has a Book cover to serve.
	HasCover bool
}

// ReadingFeedFile is the current Library file the feed serves for a Book, with
// the metadata its download filename comes from.
type ReadingFeedFile struct {
	SHA256         string
	DocumentDigest string
	Size           int64
	ReceivedAt     time.Time
	Title          string
	Author         string
}

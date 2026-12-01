package domain

import "time"

// ReadingFeedBook is one Book the Reading feed lists: a Reading Book with a
// current Library file.
type ReadingFeedBook struct {
	ID       string
	Title    string
	Author   string
	Language string
	// UpdatedAt is when the Book joined the feed: the later of its membership
	// activation (its creation when never activated) and when its current
	// Library file became current (its receipt time when that is unknown).
	UpdatedAt time.Time
	// Status is the label the feed shows: Currently reading when the Book is a
	// Current reading in any language, else To Read when its disposition is To
	// Read, else Read.
	Status string
	// Size is the current Library file's length in bytes.
	Size int64
	// HasCover is whether the Book has a Book cover to serve.
	HasCover bool
}

// ReadingFeedFile is the current Library file the feed serves for a Book, with
// the metadata its download filename comes from.
type ReadingFeedFile struct {
	SHA256 string
	Title  string
	Author string
}

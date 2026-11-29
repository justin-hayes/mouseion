package domain

import (
	"errors"
	"time"
)

// CalibreLibrary is a named credential a learner issues for the Mouseion
// plugin in one Calibre library. It is not a Device.
type CalibreLibrary struct {
	ID         string
	Name       string
	Username   string
	CreatedAt  time.Time
	LastPushAt *time.Time
	RevokedAt  *time.Time
}

// ErrCalibreBookAmbiguous reports a Calibre-Web UUID that more than one of the
// owner's Books carries as a Catalog entry identifier.
var ErrCalibreBookAmbiguous = errors.New("domain: Calibre book matches more than one Book")

// ErrCalibreLanguageChangedCurrent reports a push whose language differs from
// the Book's while that Book is the learner's Current reading; the push changes
// nothing.
var ErrCalibreLanguageChangedCurrent = errors.New("domain: Calibre push changes the language of a Current reading")

// LibraryFile is the EPUB exactly as a Calibre library pushed it (ADR 0144).
type LibraryFile struct {
	ID string
	// SHA256 is the lower-case hex SHA-256 of the file; it names the file on
	// the Library file directory.
	SHA256 string
	// DocumentDigest is KOReader's partial MD5 of the file (ADR 0142).
	DocumentDigest   string
	Size             int64
	ReceivedAt       time.Time
	CalibreLibraryID string
}

// CalibrePushBook is the metadata and kept file of a push that creates a Book.
type CalibrePushBook struct {
	OwnerID          string
	CalibreLibraryID string
	CalibreUUID      string
	Title            string
	// Author is the display value, Calibre's authors joined with " & ".
	Author string
	// Language is the canonical Book language.
	Language string
	// AsRead sends the book as one the learner has already read: a Book made or
	// restored by the push is Read, with a Previously read record.
	AsRead bool
	File   LibraryFile
	// Cover is the normalized cover the push carried, or nil. It is stored in
	// the push's transaction.
	Cover *PushedCover
}

// CalibrePushOutcome is what a push did, as the plugin is told.
type CalibrePushOutcome string

const (
	// CalibrePushAdded created a new To Read Book.
	CalibrePushAdded CalibrePushOutcome = "added"
	// CalibrePushNewFile kept a changed file as the Book's pending Library file,
	// including the first file of a known Book that had none.
	CalibrePushNewFile CalibrePushOutcome = "new_file"
	// CalibrePushUpdated refreshed a known Book's metadata or provenance.
	CalibrePushUpdated CalibrePushOutcome = "updated"
	// CalibrePushUnchanged found nothing to change.
	CalibrePushUnchanged CalibrePushOutcome = "unchanged"
	// CalibrePushRestored brought a removed Book back as To Read.
	CalibrePushRestored CalibrePushOutcome = "restored"
)

// CalibrePushResult names the Book a push reached and what it did.
type CalibrePushResult struct {
	BookID  string
	Outcome CalibrePushOutcome
	// Restored reports that the push brought a removed Book back, whatever
	// Outcome says: a file the Book already held makes it updated, not restored.
	Restored bool
	// SupersededSHA256 names the pending Library file this push replaced, if
	// any. The caller deletes its bytes once no Library file row references them.
	SupersededSHA256 string
}

// BookPushProvenance records which Calibre library last pushed a Book and when.
// A Book that has it takes its title and author from pushes alone.
type BookPushProvenance struct {
	LibraryName string
	PushedAt    time.Time
}

// PushedCover is the normalized cover a push carried: the Book's own cover,
// preferred over any Catalog-entry cover.
type PushedCover struct {
	MediaType, ContentHash string
	Bytes                  []byte
	Width, Height          int
}

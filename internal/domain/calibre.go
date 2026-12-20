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

// LibraryFile is the EPUB exactly as a Calibre library pushed it (ADR 0144).
type LibraryFile struct {
	ID string
	// SHA256 is the lower-case hex SHA-256 of the file; it names the object in
	// the bucket under library-files/.
	SHA256 string
	// DocumentDigest is KOReader's partial MD5 of the file (ADR 0142).
	DocumentDigest   string
	Size             int64
	ReceivedAt       time.Time
	CalibreLibraryID string
	// MainTextConfirmedAt is when the learner confirmed that this whole file is
	// Main text (ADR 0205 §5), or nil when no confirmation was recorded.
	MainTextConfirmedAt *time.Time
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
	File     LibraryFile
	// Cover is the normalized cover the push carried, or nil. It is stored in
	// the push's transaction.
	Cover *PushedCover
	// RequireCurrentLibraryFile accepts the push only while File.SHA256 is still
	// the Book's current Library file, revalidated under the push's transaction
	// lock (ADR 0205 §2). It carries a push that relies on the same-bytes
	// exemption so a preparation promoting another file first cannot make it
	// install undecided bytes.
	RequireCurrentLibraryFile bool
}

// ErrCurrentLibraryFileChanged reports that a push relying on the same-bytes
// exemption found the Book's current Library file changed before its write.
var ErrCurrentLibraryFileChanged = errors.New("domain: current Library file changed")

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
)

// CalibrePushResult names the Book a push reached and what it did.
type CalibrePushResult struct {
	BookID  string
	Outcome CalibrePushOutcome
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

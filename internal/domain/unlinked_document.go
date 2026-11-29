package domain

import (
	"errors"
	"time"
)

// ErrDocumentAlreadyLinked refuses linking a Document digest that a Document
// link already joins to a Book.
var ErrDocumentAlreadyLinked = errors.New("domain: document already linked")

// UnlinkedDocument is a Document a Device pushed progress for that no Document
// link joins to a Book. Title, Authors and Filename are empty when the push
// sent no metadata. Device is the name KOReader reports for itself; DeviceName
// is the Mouseion Device that pushed.
type UnlinkedDocument struct {
	Digest     string
	Title      string
	Authors    string
	Filename   string
	Percentage float64
	Device     string
	DeviceName string
	// LastPushedAt is zero and HasPosition false for a document only the KOReader
	// plugin registered: nothing was pushed, so there is no position.
	LastPushedAt time.Time
	HasPosition  bool
	// CarryingBooks is how many of the learner's Books carry the digest in a
	// content revision, current or superseded.
	CarryingBooks int
}

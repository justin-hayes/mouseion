package domain

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// Bounds on a Lookup batch. The plugin's values are far smaller (a word, its
// selection and 15 words of context either side); the limits only stop a client
// from storing unbounded text. Lengths count characters.
const (
	MaxLookupsPerBatch      = 200
	MaxLookupDocuments      = 200
	MaxLookupWordLength     = 256
	MaxLookupSelection      = 1024
	MaxLookupContextLength  = 2048
	MaxLookupDocumentTitle  = MaxKosyncMetadataLength
	MaxLookupDocumentAuthor = MaxKosyncMetadataLength
)

// ErrInvalidLookupBatch is a Lookup batch that fails validation.
var ErrInvalidLookupBatch = errors.New("invalid lookup batch")

// LookupDocument is a document a batch names: its Document digest and the
// title and authors KOReader shows for it.
type LookupDocument struct {
	Digest  string
	Title   string
	Authors string
}

// Lookup is one dictionary lookup in a document. Selection and the contexts are
// empty when the plugin sent none.
type Lookup struct {
	Digest        string
	Word          string
	Selection     string
	ContextBefore string
	ContextAfter  string
	LookedUpAt    time.Time
}

// LookupBatch is what the plugin sends in one request.
type LookupBatch struct {
	Documents []LookupDocument
	Lookups   []Lookup
}

// LookupReceipt counts how a batch was stored: new Lookups and Lookups already
// stored.
type LookupReceipt struct {
	Accepted   int
	Duplicates int
}

// BookLookup is a Lookup of a Book's linked digest with the name of the Device
// that sent it.
type BookLookup struct {
	Lookup
	DeviceName string
}

// BookLookupsPage is one page of a Book's Lookups, newest first. More is true
// when another page follows.
type BookLookupsPage struct {
	Lookups []BookLookup
	More    bool
}

// Validate reports why the batch is refused, or nil: ErrInvalidLookupBatch when
// a bound, a digest, a time or a text is wrong.
func (b LookupBatch) Validate() error {
	if len(b.Lookups) > MaxLookupsPerBatch || len(b.Documents) > MaxLookupDocuments {
		return ErrInvalidLookupBatch
	}
	for _, d := range b.Documents {
		if !KosyncDocumentReadable(d.Digest) || !lookupText(d.Title, MaxLookupDocumentTitle) || !lookupText(d.Authors, MaxLookupDocumentAuthor) {
			return ErrInvalidLookupBatch
		}
	}
	for _, l := range b.Lookups {
		if !KosyncDocumentReadable(l.Digest) ||
			strings.TrimSpace(l.Word) == "" || !lookupText(l.Word, MaxLookupWordLength) ||
			!lookupText(l.Selection, MaxLookupSelection) ||
			!lookupText(l.ContextBefore, MaxLookupContextLength) ||
			!lookupText(l.ContextAfter, MaxLookupContextLength) ||
			l.LookedUpAt.IsZero() || l.LookedUpAt.Unix() <= 0 || l.LookedUpAt.Year() > 9999 {
			return ErrInvalidLookupBatch
		}
	}
	return nil
}

// lookupText is true when s is valid UTF-8 without a NUL, which PostgreSQL text
// cannot hold, and at most limit characters.
func lookupText(s string, limit int) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= limit
}

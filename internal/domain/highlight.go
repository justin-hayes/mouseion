package domain

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// Bounds on a Highlight batch (spec #2895). Lengths count characters, except
// the key and the xpointers, which are ASCII in practice. They only stop a
// client from storing unbounded text.
const (
	MaxHighlightDocuments  = 200
	MaxHighlightChanges    = 500 // upserts plus deletes in one batch
	MaxHighlightKey        = 64
	MaxHighlightXPointer   = 2048
	MaxHighlightText       = 16384
	MaxHighlightNote       = 16384
	MaxHighlightChapter    = 1024
	MaxHighlightStyle      = 32 // drawer and colour
	MaxHighlightDocTitle   = MaxKosyncMetadataLength
	MaxHighlightDocAuthors = MaxKosyncMetadataLength
)

// ErrInvalidHighlightBatch is a Highlight batch that fails validation.
var ErrInvalidHighlightBatch = errors.New("invalid highlight batch")

// Highlight is one passage the learner marked in a document in KOReader. Its
// Key is KOReader's own identifier for it (the annotation's datetime), unique
// within a Document digest. Pos0 and Pos1 are the xpointers that bound it.
type Highlight struct {
	Digest     string
	Key        string
	CreatedAt  time.Time
	UpdatedAt  time.Time
	Pos0, Pos1 string
	Text       string
	// TextEdited is true when the learner edited the selected text.
	TextEdited bool
	Note       string
	Chapter    string
	Drawer     string
	Color      string
}

// HighlightDelete names a Highlight removed on the device.
type HighlightDelete struct {
	Digest string
	Key    string
}

// HighlightBatch is what the plugin sends in one request. Upserts and deletes
// apply in the order given, upserts first.
type HighlightBatch struct {
	Documents []LookupDocument
	Upserts   []Highlight
	Deletes   []HighlightDelete
}

// HighlightReceipt counts the Highlights a batch stored and removed.
type HighlightReceipt struct {
	Upserted int
	Deleted  int
}

// BookHighlight is a Highlight of a Book's linked digest with the name of the
// Device that sent it.
type BookHighlight struct {
	Highlight
	DeviceName string
}

// BookHighlightsPage is one page of a Book's Highlights in reading order. More
// is true when another page follows.
type BookHighlightsPage struct {
	Highlights []BookHighlight
	More       bool
}

// SortBookHighlights orders Highlights in reading order: by the spine item
// Pos0 points into, then creation time, then key. A Pos0 that is not an
// xpointer sorts after the rest.
func SortBookHighlights(highlights []BookHighlight) {
	fragment := func(h BookHighlight) uint64 {
		n, err := ParseDocFragment(h.Pos0)
		if err != nil {
			return ^uint64(0)
		}
		return n
	}
	slices.SortStableFunc(highlights, func(a, b BookHighlight) int {
		if c := compareUint64(fragment(a), fragment(b)); c != 0 {
			return c
		}
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
}

func compareUint64(a, b uint64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// PageBookHighlights sorts the Highlights and returns limit of them after
// skipping offset, and whether more follow.
func PageBookHighlights(all []BookHighlight, offset, limit int) BookHighlightsPage {
	SortBookHighlights(all)
	offset = min(max(offset, 0), len(all))
	all = all[offset:]
	page := BookHighlightsPage{More: len(all) > limit}
	if page.More {
		all = all[:limit]
	}
	page.Highlights = all
	return page
}

// Digests lists the Document digests the batch names. A document that links may
// free data that waited for it.
func (b HighlightBatch) Digests() []string {
	digests := make([]string, 0, len(b.Upserts)+len(b.Deletes)+len(b.Documents))
	for _, h := range b.Upserts {
		digests = append(digests, h.Digest)
	}
	for _, d := range b.Deletes {
		digests = append(digests, d.Digest)
	}
	for _, d := range b.Documents {
		digests = append(digests, d.Digest)
	}
	return digests
}

// Validate reports why the batch is refused, or nil: ErrInvalidHighlightBatch
// when a bound, a digest, a time or a text is wrong.
func (b HighlightBatch) Validate() error {
	if len(b.Documents) > MaxHighlightDocuments || len(b.Upserts)+len(b.Deletes) > MaxHighlightChanges {
		return ErrInvalidHighlightBatch
	}
	for _, d := range b.Documents {
		if !KosyncDocumentReadable(d.Digest) || !lookupText(d.Title, MaxHighlightDocTitle) || !lookupText(d.Authors, MaxHighlightDocAuthors) {
			return ErrInvalidHighlightBatch
		}
	}
	for _, d := range b.Deletes {
		if !KosyncDocumentReadable(d.Digest) || !highlightKeyValid(d.Key) {
			return ErrInvalidHighlightBatch
		}
	}
	for _, h := range b.Upserts {
		if !KosyncDocumentReadable(h.Digest) || !highlightKeyValid(h.Key) ||
			!highlightTimeValid(h.CreatedAt) || !highlightTimeValid(h.UpdatedAt) ||
			strings.TrimSpace(h.Pos0) == "" || !lookupText(h.Pos0, MaxHighlightXPointer) ||
			strings.TrimSpace(h.Pos1) == "" || !lookupText(h.Pos1, MaxHighlightXPointer) ||
			!lookupText(h.Text, MaxHighlightText) || !lookupText(h.Note, MaxHighlightNote) ||
			!lookupText(h.Chapter, MaxHighlightChapter) ||
			!lookupText(h.Drawer, MaxHighlightStyle) || !lookupText(h.Color, MaxHighlightStyle) {
			return ErrInvalidHighlightBatch
		}
	}
	return nil
}

func highlightKeyValid(key string) bool {
	return strings.TrimSpace(key) != "" && lookupText(key, MaxHighlightKey)
}

func highlightTimeValid(t time.Time) bool {
	return !t.IsZero() && t.Unix() > 0 && t.Year() <= 9999
}

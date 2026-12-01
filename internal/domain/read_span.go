package domain

import (
	"errors"
	"time"
)

// Bounds on a Read span batch. Lengths count characters. Two minutes is the
// most a screen's text is held to have been read: KOReader closes a span when
// the screen changes and the plugin caps one at 120 seconds, so a longer span
// is a bug in the sender. A batch at most fills one plugin flush. StartXPointer
// and EndXPointer are opaque crengine xpointers, bounded like a kosync progress
// string.
const (
	MaxReadSpansPerBatch      = 200
	MaxReadSpanDocuments      = 200
	MinReadSpanDuration       = 1
	MaxReadSpanDuration       = 120
	MaxReadSpanXPointer       = MaxKosyncProgressLength
	MaxReadSpanDocumentTitle  = MaxKosyncMetadataLength
	MaxReadSpanDocumentAuthor = MaxKosyncMetadataLength
)

// ReadSpanStartTolerance is how far a span's start may be ahead of the server's
// clock and still be accepted: enough for a Device whose clock runs fast by a
// little, no more.
const ReadSpanStartTolerance = 5 * time.Minute

// ErrInvalidReadSpanBatch is a Read span batch that fails validation.
var ErrInvalidReadSpanBatch = errors.New("invalid read span batch")

// ReadSpanDocument is a document a batch names: its Document digest and the
// title and authors KOReader shows for it.
type ReadSpanDocument struct {
	Digest  string
	Title   string
	Authors string
}

// ReadSpan is one stretch of a document the learner's screen showed: the
// xpointers of its start and end, when it was shown and for how many seconds.
// DeviceID is the Mouseion Device that sent a stored span; a batch leaves it
// empty.
type ReadSpan struct {
	Digest        string
	DeviceID      string
	StartXPointer string
	EndXPointer   string
	Start         time.Time
	Duration      int
}

// ReadSpanBatch is what the plugin sends in one request.
type ReadSpanBatch struct {
	Documents []ReadSpanDocument
	Spans     []ReadSpan
}

// ReadSpanReceipt counts how a batch was stored: new Read spans and Read spans
// already stored.
type ReadSpanReceipt struct {
	Accepted   int
	Duplicates int
}

// Validate reports why the batch is refused, or nil: ErrInvalidReadSpanBatch
// when a bound, a digest, a time, a duration or an xpointer is wrong, a span's
// digest is not among the batch's documents, or a span starts later than at
// plus ReadSpanStartTolerance (at is the server time it was received).
func (b ReadSpanBatch) Validate(at time.Time) error {
	if len(b.Spans) > MaxReadSpansPerBatch || len(b.Documents) > MaxReadSpanDocuments {
		return ErrInvalidReadSpanBatch
	}
	named := make(map[string]bool, len(b.Documents))
	for _, d := range b.Documents {
		named[d.Digest] = true
		if !KosyncDocumentReadable(d.Digest) || !lookupText(d.Title, MaxReadSpanDocumentTitle) || !lookupText(d.Authors, MaxReadSpanDocumentAuthor) {
			return ErrInvalidReadSpanBatch
		}
	}
	for _, s := range b.Spans {
		if !KosyncDocumentReadable(s.Digest) || !named[s.Digest] ||
			s.Duration < MinReadSpanDuration || s.Duration > MaxReadSpanDuration ||
			s.Start.IsZero() || s.Start.Unix() <= 0 || s.Start.Year() > 9999 ||
			s.Start.After(at.Add(ReadSpanStartTolerance)) ||
			!readSpanXPointer(s.StartXPointer) || !readSpanXPointer(s.EndXPointer) {
			return ErrInvalidReadSpanBatch
		}
	}
	return nil
}

// readSpanXPointer reports whether s is a crengine xpointer: a bounded, valid
// text that begins with a DocFragment step.
func readSpanXPointer(s string) bool {
	if !lookupText(s, MaxReadSpanXPointer) {
		return false
	}
	_, err := ParseDocFragment(s)
	return err == nil
}

// LookupDocuments are the batch's documents as the registration of a document
// the plugin saw takes them: the digest, title and authors, as for Lookups.
func (b ReadSpanBatch) LookupDocuments() []PluginDocument {
	documents := make([]PluginDocument, 0, len(b.Documents))
	for _, d := range b.Documents {
		documents = append(documents, PluginDocument(d))
	}
	return documents
}

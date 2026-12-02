package domain

import (
	"errors"
	"time"
)

// Bounds on a Book status batch. Lengths count characters. A batch is at most
// one flush of the plugin's queue; a first-run sweep larger than this is split
// into several. Title and authors are bounded like a kosync progress string's
// metadata.
const (
	MaxBookStatusesPerBatch     = 200
	MaxBookStatusDocuments      = 200
	MaxBookStatusDocumentTitle  = MaxKosyncMetadataLength
	MaxBookStatusDocumentAuthor = MaxKosyncMetadataLength
)

// BookStatusObservedTolerance is how far a report's observed time may be ahead
// of the server's clock and still be accepted: enough for a Device whose clock
// runs fast by a little, no more.
const BookStatusObservedTolerance = 5 * time.Minute

// ErrInvalidBookStatusBatch is a Book status batch that fails validation.
var ErrInvalidBookStatusBatch = errors.New("invalid book status batch")

// BookStatus is KOReader's status for a Book on a Device.
type BookStatus string

const (
	BookStatusReading   BookStatus = "reading"
	BookStatusAbandoned BookStatus = "abandoned"
	BookStatusComplete  BookStatus = "complete"
)

// valid reports whether s is a status KOReader keeps.
func (s BookStatus) valid() bool {
	return s == BookStatusReading || s == BookStatusAbandoned || s == BookStatusComplete
}

// BookStatusDocument is a document a batch names: its Document digest and the
// title and authors KOReader shows for it.
type BookStatusDocument struct {
	Digest  string
	Title   string
	Authors string
}

// BookStatusReport is one status the plugin saw: the Document digest, the
// status, the calendar date it last changed (YYYY-MM-DD), when the plugin saw
// it and whether it came from the first-run sweep. DeviceID is the Mouseion
// Device that sent a stored report; a batch leaves it empty.
type BookStatusReport struct {
	Digest     string
	DeviceID   string
	Status     BookStatus
	StatusDate string
	ObservedAt time.Time
	Backfill   bool
}

// BookStatusBatch is what the plugin sends in one request.
type BookStatusBatch struct {
	Documents []BookStatusDocument
	Statuses  []BookStatusReport
}

// BookStatusReceipt counts how a batch was stored: new Book status reports and
// reports already stored.
type BookStatusReceipt struct {
	Accepted   int
	Duplicates int
}

// Validate reports why the batch is refused, or nil: ErrInvalidBookStatusBatch
// when a bound, a digest, a status, a status date, a text or an observed time is
// wrong, a report's digest is not among the batch's documents, or a report's
// observed time is later than at plus BookStatusObservedTolerance (at is the
// server time it was received).
func (b BookStatusBatch) Validate(at time.Time) error {
	if len(b.Statuses) > MaxBookStatusesPerBatch || len(b.Documents) > MaxBookStatusDocuments {
		return ErrInvalidBookStatusBatch
	}
	named := make(map[string]bool, len(b.Documents))
	for _, d := range b.Documents {
		named[d.Digest] = true
		if !KosyncDocumentReadable(d.Digest) || !lookupText(d.Title, MaxBookStatusDocumentTitle) || !lookupText(d.Authors, MaxBookStatusDocumentAuthor) {
			return ErrInvalidBookStatusBatch
		}
	}
	for _, r := range b.Statuses {
		if !KosyncDocumentReadable(r.Digest) || !named[r.Digest] || !r.Status.valid() ||
			!bookStatusDate(r.StatusDate) ||
			r.ObservedAt.IsZero() || r.ObservedAt.Unix() <= 0 || r.ObservedAt.Year() > 9999 ||
			r.ObservedAt.After(at.Add(BookStatusObservedTolerance)) {
			return ErrInvalidBookStatusBatch
		}
	}
	return nil
}

// bookStatusDate reports whether s is a calendar date written YYYY-MM-DD.
func bookStatusDate(s string) bool {
	date, err := time.Parse(time.DateOnly, s)
	return err == nil && date.Format(time.DateOnly) == s
}

// BookStatusCompletionTime is when a Finished Book status records its Reading
// completion: observedAt when it is within one day of the status date, else
// noon UTC on the status date. The status date has no time zone, so the day
// either side covers a Device whose clock is on another calendar day.
func BookStatusCompletionTime(statusDate, observedAt time.Time) time.Time {
	const day = 24 * time.Hour
	if observedAt.Before(statusDate.Add(-day)) || observedAt.After(statusDate.Add(day)) {
		return statusDate.Add(12 * time.Hour)
	}
	return observedAt
}

// BookStatusBackfillCompletionTime is when a backfill Finished Book status
// records its Reading completion: noon UTC on the report's status date. A
// first-run sweep knows the date a status last changed, not the time of day, so
// the date alone dates it.
func BookStatusBackfillCompletionTime(statusDate time.Time) time.Time {
	return time.Date(statusDate.Year(), statusDate.Month(), statusDate.Day(), 12, 0, 0, 0, time.UTC)
}

// PluginDocuments are the batch's documents as the registration of a document
// the plugin saw takes them: the digest, title and authors.
func (b BookStatusBatch) PluginDocuments() []PluginDocument {
	documents := make([]PluginDocument, 0, len(b.Documents))
	for _, d := range b.Documents {
		documents = append(documents, PluginDocument(d))
	}
	return documents
}

package domain

import (
	"errors"
	"time"
)

// Bounds on a Page visit batch. Lengths count characters. A visit is at most a
// day long: KOReader closes a page's visit when the reader leaves it, so a
// longer one is a book left open, not reading.
const (
	MaxPageVisitsPerBatch    = 1000
	MaxPageVisitDocuments    = 200
	MaxPageVisitDuration     = 86400
	MaxPageVisitPages        = 1_000_000
	MaxStatisticsLanguageLen = 64
)

// ErrInvalidPageVisitBatch is a Page visit batch that fails validation.
var ErrInvalidPageVisitBatch = errors.New("invalid page visit batch")

// PageVisitDocument is a document a batch names: its Document digest and the
// title, authors, language and page count KOReader's statistics hold for it.
// Language is empty and Pages is zero when KOReader recorded none.
type PageVisitDocument struct {
	Digest   string
	Title    string
	Authors  string
	Language string
	Pages    int
}

// PageVisit is one stay on a page: the page, the page count of the layout at
// the time, when the reader arrived and how many seconds they stayed. DeviceID
// is the Mouseion Device that sent a stored visit; a batch leaves it empty.
type PageVisit struct {
	Digest     string
	DeviceID   string
	Page       int
	TotalPages int
	Start      time.Time
	Duration   int
}

// PageVisitBatch is what the plugin sends in one request.
type PageVisitBatch struct {
	Documents []PageVisitDocument
	Visits    []PageVisit
}

// PageVisitReceipt counts how a batch was stored: new Page visits and Page
// visits already stored.
type PageVisitReceipt struct {
	Accepted   int
	Duplicates int
}

// Validate reports why the batch is refused, or nil: ErrInvalidPageVisitBatch
// when a bound, a digest, a time, a page or a text is wrong, or a visit's digest
// is not among the batch's documents.
func (b PageVisitBatch) Validate() error {
	if len(b.Visits) > MaxPageVisitsPerBatch || len(b.Documents) > MaxPageVisitDocuments {
		return ErrInvalidPageVisitBatch
	}
	named := make(map[string]bool, len(b.Documents))
	for _, d := range b.Documents {
		named[d.Digest] = true
		if !pageVisitDocumentValid(d) {
			return ErrInvalidPageVisitBatch
		}
	}
	for _, v := range b.Visits {
		if !pageVisitValid(v, named) {
			return ErrInvalidPageVisitBatch
		}
	}
	return nil
}

func pageVisitDocumentValid(d PageVisitDocument) bool {
	return KosyncDocumentReadable(d.Digest) && lookupText(d.Title, MaxLookupDocumentTitle) && lookupText(d.Authors, MaxLookupDocumentAuthor) &&
		lookupText(d.Language, MaxStatisticsLanguageLen) && d.Pages >= 0 && d.Pages <= MaxPageVisitPages
}

func pageVisitValid(v PageVisit, named map[string]bool) bool {
	return KosyncDocumentReadable(v.Digest) && named[v.Digest] &&
		v.TotalPages >= 1 && v.TotalPages <= MaxPageVisitPages && v.Page >= 1 && v.Page <= v.TotalPages &&
		v.Duration >= 1 && v.Duration <= MaxPageVisitDuration &&
		!v.Start.IsZero() && v.Start.Unix() > 0 && v.Start.Year() <= 9999
}

// LookupDocuments are the batch's documents as the registration of a document
// the plugin saw takes them: the digest only. Statistics titles and authors stay
// in the statistics documents, and the listings fall back to the one seen most
// recently, so the first batch to name a document does not fix its title.
func (b PageVisitBatch) LookupDocuments() []PluginDocument {
	documents := make([]PluginDocument, 0, len(b.Documents))
	for _, d := range b.Documents {
		documents = append(documents, PluginDocument{Digest: d.Digest})
	}
	return documents
}

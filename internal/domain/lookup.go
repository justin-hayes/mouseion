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

// PluginDocument is a document a plugin batch (Lookups, Highlights, page visits) names: its Document digest and the
// title and authors KOReader shows for it.
type PluginDocument struct {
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
	Documents []PluginDocument
	Lookups   []Lookup
}

// LookupReceipt counts how a batch was stored: new Lookups and Lookups already
// stored.
type LookupReceipt struct {
	Accepted   int
	Duplicates int
}

// LookupUnresolvedReason is why a Lookup could not be tied to an occurrence in
// its Book's text.
type LookupUnresolvedReason string

// The reasons a Lookup stays unresolved.
const (
	// LookupNoLink: the Lookup's document is linked to no Book.
	LookupNoLink LookupUnresolvedReason = "no_link"
	// LookupNoText: the Book has no text, as a Previously read Book that was
	// never acquired.
	LookupNoText LookupUnresolvedReason = "no_text"
	// LookupNoAnalysis: the Book has text but no current completed analysis.
	LookupNoAnalysis LookupUnresolvedReason = "no_analysis"
	// LookupNotFound: the Lookup's context is in none of the Book's units, or its
	// match covers no analysed word.
	LookupNotFound LookupUnresolvedReason = "not_found"
	// LookupAmbiguous: the Lookup's context matches more than once.
	LookupAmbiguous LookupUnresolvedReason = "ambiguous"
)

// LookupSentence is the sentence a resolved Lookup was made in, split around
// the surface the learner selected.
type LookupSentence struct {
	Before, Surface, After string
}

// LookupIdentity is the vocabulary identity of the occurrence a Lookup resolved
// to, as the Book's current decisions give it.
type LookupIdentity struct {
	Language, CanonicalLemma string
	UPOS                     UPOS
	LexicalDiscriminator     string
	// Headword is the imported source's citation form, empty for a modern
	// language and for an identity a learner's correction moved.
	Headword string
}

// LookupResolution is how a Book's Lookup reads against the Book's current
// analysis. The zero value is a Lookup not tried yet.
type LookupResolution struct {
	// Tried is false when the Lookup has no resolution against the Book's current
	// analysis: it is new, or the analysis changed since.
	Tried bool
	// Reason is why a tried Lookup is unresolved; it is empty for a resolved one.
	Reason LookupUnresolvedReason
	// Resolved is true when the Lookup was found at an occurrence.
	Resolved bool
	// Sentence is the sentence the surface sits in; it is set when Resolved.
	Sentence LookupSentence
	// Identity is the occurrence's effective vocabulary identity. It is nil for a
	// resolved occurrence that counts as no word: a proper noun, a particle, an
	// excluded occurrence.
	Identity *LookupIdentity
	// Words are the words of the Multiword token the occurrence is part of, in
	// order, each with its own identity; it is empty for an occurrence outside any
	// Multiword token.
	Words []LookupWord
}

// LookupWord is one word of a Multiword token a Lookup resolved to: its surface
// and its effective vocabulary identity, nil when it counts as no word.
type LookupWord struct {
	Surface  string
	Identity *LookupIdentity
}

// Listed reports whether the Book's Lookups list shows this Lookup. A Lookup
// that is not yet tried, or tried and unresolved, is listed; a resolved one only
// when its occurrence names a word, which for a Multiword token means at least
// one of its words does. A resolved occurrence with no word is left out, so a
// later Lemma correction can bring it back.
func (r LookupResolution) Listed() bool {
	if !r.Resolved {
		return true
	}
	if len(r.Words) > 0 {
		for _, word := range r.Words {
			if word.Identity != nil {
				return true
			}
		}
		return false
	}
	return r.Identity != nil
}

// BookLookup is a Lookup of a Book's linked digest with the name of the Device
// that sent it and its resolution.
type BookLookup struct {
	Lookup
	DeviceName string
	Resolution LookupResolution
}

// BookLookupsPage is one page of a Book's Lookups, newest first. More is true
// when another page follows, and Total is how many listed Lookups the Book has
// across every page, so a page past the last one still knows there are some.
type BookLookupsPage struct {
	Lookups []BookLookup
	More    bool
	Total   int
}

// LookupOccurrenceKey is the occurrence a listed Lookup belongs to: two Lookups
// with one key are one card. A resolved Lookup's key is the token it resolved
// to in the Book's current analysis; one with no token is keyed by its Document
// digest, selection and context. The looked-up word is never part of it,
// because a dictionary retry changes it (spec #3598).
type LookupOccurrenceKey struct {
	// Token is the token a resolved Lookup names; HasToken reports whether the
	// Lookup resolved to one.
	Token    LookupTokenKey
	HasToken bool
	// Digest, Selection, ContextBefore and ContextAfter identify a Lookup that
	// has no token.
	Digest, Selection, ContextBefore, ContextAfter string
}

// LookupTokenKey names one token of one analysis of one Book. A store that has
// fewer facts leaves the rest zero, so long as tokens it must keep apart stay
// apart.
type LookupTokenKey struct {
	AnalysisRunID, CorpusID, UnitID string
	SentenceOrdinal, TokenOrdinal   int64
}

// BookLookupEntry is one of a Book's Lookups with the key of the occurrence it
// belongs to.
type BookLookupEntry struct {
	Lookup BookLookup
	Key    LookupOccurrenceKey
}

// PageBookLookups merges repeats of one occurrence, drops the resolved
// occurrences that name no word, and pages the rest. Entries must be sorted
// newest first, so the first entry of an occurrence is its newest and its card
// takes that entry's date, Device and raw strings. Total is the number of
// listed cards before the page is cut.
func PageBookLookups(entries []BookLookupEntry, offset, limit int) BookLookupsPage {
	merged := entries[:0]
	seen := make(map[LookupOccurrenceKey]bool, len(entries))
	for _, entry := range entries {
		if seen[entry.Key] {
			continue
		}
		seen[entry.Key] = true
		if !entry.Lookup.Resolution.Listed() {
			continue
		}
		merged = append(merged, entry)
	}
	total := len(merged)
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	merged = merged[offset:]
	page := BookLookupsPage{More: len(merged) > limit, Total: total}
	if page.More {
		merged = merged[:limit]
	}
	for _, entry := range merged {
		page.Lookups = append(page.Lookups, entry.Lookup)
	}
	return page
}

// Digests lists the Document digests the batch's Lookups and documents name. A
// document that links may free Lookups that waited for it.
func (b LookupBatch) Digests() []string {
	digests := make([]string, 0, len(b.Lookups)+len(b.Documents))
	for _, l := range b.Lookups {
		digests = append(digests, l.Digest)
	}
	for _, d := range b.Documents {
		digests = append(digests, d.Digest)
	}
	return digests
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

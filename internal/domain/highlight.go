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
	Documents []PluginDocument
	Upserts   []Highlight
	Deletes   []HighlightDelete
}

// HighlightReceipt counts the Highlights a batch stored and removed.
type HighlightReceipt struct {
	Upserted int
	Deleted  int
}

// HighlightUnresolvedReason is why a Highlight could not be tied to the
// sentences it covers (spec #2896).
type HighlightUnresolvedReason string

const (
	// HighlightNoLink: the Highlight's document is linked to no Book.
	HighlightNoLink HighlightUnresolvedReason = "no_link"
	// HighlightNoText: the Book has no text, as a Previously read Book that was
	// never acquired.
	HighlightNoText HighlightUnresolvedReason = "no_text"
	// HighlightNoAnalysis: the Book has text but no current completed analysis.
	HighlightNoAnalysis HighlightUnresolvedReason = "no_analysis"
	// HighlightCrossesChapters: the Highlight starts in one spine item and ends
	// in another.
	HighlightCrossesChapters HighlightUnresolvedReason = "crosses_chapters"
	// HighlightOutsideAnalysedText: the spine item is not in the analysed text:
	// it has no unit, the unit is left out of Study, or no analysed sentence
	// covers the match.
	HighlightOutsideAnalysedText HighlightUnresolvedReason = "outside_analysed_text"
	// HighlightTextEdited: the learner edited the selected text on the device,
	// so it is no longer the Book's text.
	HighlightTextEdited HighlightUnresolvedReason = "text_edited"
	// HighlightNotFound: the text is not in the spine item's text, or the
	// xpointer is malformed.
	HighlightNotFound HighlightUnresolvedReason = "not_found"
	// HighlightAmbiguous: the text is in the spine item's text more than once.
	HighlightAmbiguous HighlightUnresolvedReason = "ambiguous"
)

// HighlightResolution is what finding a Highlight in its Book's current analysis
// came to. The zero value is not tried yet, or stale: resolved against another
// analysis than the Book's current one.
type HighlightResolution struct {
	// Tried is true once the Highlight has been resolved against the Book's
	// current analysis, or has an unresolved reason that holds without one.
	Tried bool
	// Resolved is true when the Highlight was found exactly once.
	Resolved bool
	Reason   HighlightUnresolvedReason
	// AnalysisRunID, CorpusID and Unit name where a resolved Highlight sits;
	// Span is its rune offsets in the unit's text, End exclusive.
	AnalysisRunID, CorpusID, Unit string
	Span                          LookupSpan
	// Sentences are the ordinals of every sentence of the unit the span
	// overlaps, in order. The first is the Highlight's study sentence.
	Sentences []int64
}

// Digests lists the Document digests the batch's Highlights, deletes and
// documents name. A Highlight stored, changed or removed, or a document that
// links, may change what the Book's job has to resolve.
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

// BookHighlight is a Highlight of a Book's linked digest with the name of the
// Device that sent it and its resolution.
type BookHighlight struct {
	Highlight
	DeviceName string
	Resolution HighlightResolution
	// Study is where "Study this sentence" opens, read when the Book is shown
	// and never stored. It is nil when the Highlight is unresolved or has no
	// study sentence.
	Study *HighlightStudy
}

// HighlightStudy is the Sentence study target of a resolved Highlight: its first
// covered sentence, and the span's first and last word in that sentence.
type HighlightStudy struct {
	// Sentence is the first covered sentence's ordinal.
	Sentence int64
	// Target is the ordinal of the span's first word in that sentence, and
	// Through the ordinal of its last: the words to emphasise are Target to
	// Through. Surface is the target word as written.
	Target, Through int64
	Surface         string
	// Unavailable is set when the sentence overlaps a speaker label, which
	// Sentence study refuses (ADR 0103).
	Unavailable bool
}

// BookHighlightsPage is one page of a Book's Highlights in display order. More
// is true when another page follows.
type BookHighlightsPage struct {
	Highlights []BookHighlight
	More       bool
}

// HighlightSentenceSpan is one analysed sentence of a unit: its ordinal and its
// rune offsets in the unit's text, End exclusive.
type HighlightSentenceSpan struct {
	Ordinal    int64
	Start, End int64
}

// HighlightSpineIndex is the spine index of the unit a Highlight lies in.
// DocFragment[N] of its xpointers is the Nth spine item, counted from 1. Two
// different fragments are HighlightCrossesChapters; an xpointer that is not a
// DocFragment location is HighlightNotFound. The reason is empty when the index
// is valid.
func HighlightSpineIndex(pos0, pos1 string) (uint64, HighlightUnresolvedReason) {
	start, err := ParseDocFragment(pos0)
	if err != nil {
		return 0, HighlightNotFound
	}
	end, err := ParseDocFragment(pos1)
	if err != nil {
		return 0, HighlightNotFound
	}
	if start != end {
		return 0, HighlightCrossesChapters
	}
	return start, ""
}

// MatchHighlight finds the Highlight's text in the unit's text: its span in the
// unit's original rune offsets, with an empty reason. The texts compare
// Unicode-normalised, with each run of whitespace as one space, soft hyphens
// removed and case kept. A text found nowhere is HighlightNotFound, and one found
// more than once is HighlightAmbiguous, so no guess picks the wrong place.
func MatchHighlight(unitText, highlightText string) (LookupSpan, HighlightUnresolvedReason) {
	span, finding := NewLookupText(unitText).FindSurface(highlightText)
	switch finding {
	case LookupOneMatch:
		return span, ""
	case LookupManyMatches:
		return LookupSpan{}, HighlightAmbiguous
	case LookupNoMatch:
	}
	return LookupSpan{}, HighlightNotFound
}

// CoveredSentences lists, in order, the ordinals of every sentence the span
// overlaps. A sentence the span only touches at its edge is not covered.
func CoveredSentences(span LookupSpan, sentences []HighlightSentenceSpan) []int64 {
	var covered []int64
	for _, s := range sentences {
		if s.Start < int64(span.End) && s.End > int64(span.Start) {
			covered = append(covered, s.Ordinal)
		}
	}
	return covered
}

// SortBookHighlights orders Highlights for display: the resolved ones by their
// position in the Book (spine item, then offset in it), then the unresolved ones
// by creation time, then key.
func SortBookHighlights(highlights []BookHighlight) {
	slices.SortStableFunc(highlights, func(a, b BookHighlight) int {
		ra, rb := a.Resolution.Resolved, b.Resolution.Resolved
		switch {
		case ra && !rb:
			return -1
		case !ra && rb:
			return 1
		case ra:
			if c := compareUint64(highlightFragment(a), highlightFragment(b)); c != 0 {
				return c
			}
			if c := a.Resolution.Span.Start - b.Resolution.Span.Start; c != 0 {
				return c
			}
		}
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
}

// highlightFragment is the spine index Pos0 points into; a Pos0 that is not an
// xpointer sorts after the rest.
func highlightFragment(h BookHighlight) uint64 {
	n, err := ParseDocFragment(h.Pos0)
	if err != nil {
		return ^uint64(0)
	}
	return n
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

// Validate reports why the batch is refused, or nil: ErrInvalidHighlightBatch
// when a bound, a digest, a time or a text is wrong.
func (b HighlightBatch) Validate() error {
	if len(b.Documents) > MaxHighlightDocuments || len(b.Upserts)+len(b.Deletes) > MaxHighlightChanges {
		return ErrInvalidHighlightBatch
	}
	for _, d := range b.Documents {
		if !highlightDocumentValid(d) {
			return ErrInvalidHighlightBatch
		}
	}
	for _, d := range b.Deletes {
		if !highlightDeleteValid(d) {
			return ErrInvalidHighlightBatch
		}
	}
	for _, h := range b.Upserts {
		if !highlightUpsertValid(h) {
			return ErrInvalidHighlightBatch
		}
	}
	return nil
}

func highlightDocumentValid(d PluginDocument) bool {
	return KosyncDocumentReadable(d.Digest) && lookupText(d.Title, MaxHighlightDocTitle) && lookupText(d.Authors, MaxHighlightDocAuthors)
}

func highlightDeleteValid(d HighlightDelete) bool {
	return KosyncDocumentReadable(d.Digest) && highlightKeyValid(d.Key)
}

func highlightUpsertValid(h Highlight) bool {
	return KosyncDocumentReadable(h.Digest) && highlightKeyValid(h.Key) &&
		highlightTimeValid(h.CreatedAt) && highlightTimeValid(h.UpdatedAt) &&
		strings.TrimSpace(h.Pos0) != "" && lookupText(h.Pos0, MaxHighlightXPointer) &&
		strings.TrimSpace(h.Pos1) != "" && lookupText(h.Pos1, MaxHighlightXPointer) &&
		lookupText(h.Text, MaxHighlightText) && lookupText(h.Note, MaxHighlightNote) &&
		lookupText(h.Chapter, MaxHighlightChapter) &&
		lookupText(h.Drawer, MaxHighlightStyle) && lookupText(h.Color, MaxHighlightStyle)
}

func highlightKeyValid(key string) bool {
	return strings.TrimSpace(key) != "" && lookupText(key, MaxHighlightKey)
}

func highlightTimeValid(t time.Time) bool {
	return !t.IsZero() && t.Unix() > 0 && t.Year() <= 9999
}

// HighlightWord is a word of a sentence under a Highlight's span.
type HighlightWord struct {
	Ordinal     int64
	Surface     string
	Punctuation bool
	// Last is the ordinal of the word's last word when it stands for a whole
	// Multiword token, whose Surface is then the written form. Zero for an
	// ordinary word.
	Last int64
}

// End is the ordinal of the last word the word covers.
func (w HighlightWord) End() int64 {
	return max(w.Ordinal, w.Last)
}

// CollapseMultiwordHighlightWords merges the words that share a Multiword token
// into one word with the token's written form, so a span over the token covers
// it once. words are in order; multiword[i] is the token words[i] belongs to,
// with an empty WrittenForm for an ordinary word, and must be as long as words.
func CollapseMultiwordHighlightWords(words []HighlightWord, multiword []MultiwordRange) []HighlightWord {
	collapsed := make([]HighlightWord, 0, len(words))
	for i, w := range words {
		m := multiword[i]
		if m.WrittenForm == "" {
			collapsed = append(collapsed, w)
			continue
		}
		if n := len(collapsed); n > 0 && collapsed[n-1].Ordinal == m.First && collapsed[n-1].Last == m.Last {
			continue
		}
		collapsed = append(collapsed, HighlightWord{Ordinal: m.First, Last: m.Last, Surface: m.WrittenForm, Punctuation: w.Punctuation})
	}
	return collapsed
}

// MultiwordRange is the Multiword token a word belongs to: the ordinals of its
// first and last word and its written form. The zero value is no token.
type MultiwordRange struct {
	First, Last int64
	WrittenForm string
}

// HighlightStudyWords picks the words Sentence study emphasises for a span's
// words in order: the first and the last that are not punctuation, or the first
// and the last when all are. It reports false when there are none.
func HighlightStudyWords(words []HighlightWord) (first, last HighlightWord, ok bool) {
	if len(words) == 0 {
		return HighlightWord{}, HighlightWord{}, false
	}
	first, last = words[0], words[len(words)-1]
	for _, w := range words {
		if !w.Punctuation {
			first = w
			break
		}
	}
	for _, w := range slices.Backward(words) {
		if !w.Punctuation {
			last = w
			break
		}
	}
	return first, last, true
}

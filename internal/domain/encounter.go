package domain

import (
	"slices"
	"sort"
	"time"
)

const (
	// MinEncounterSpanDuration is the shortest Read span whose text counts. A
	// span shorter than this is too brief to have been read, so a page flipped
	// past gives no Encounters.
	MinEncounterSpanDuration = 5 * time.Second
	// EncounterNewlyShowsWindow is how soon after the previous counting span a
	// span must start for its text to be the same reading. A span that starts
	// later than this on the same Document digest counts its text anew.
	EncounterNewlyShowsWindow = 10 * time.Minute
)

// EncounterPiece is one unit's part of a placed Read span: code-point offsets
// into the unit's stored text, start inclusive and end exclusive.
type EncounterPiece struct {
	Unit  string
	Start int64
	End   int64
}

// EncounterSpan is a Read span of a Document digest with its placed pieces in
// the Book's current analysis. A span with no pieces could not be placed, was
// too coarse, or fell outside the analysed text. DeviceID is the Device that
// sent the span; any Device counts.
type EncounterSpan struct {
	Digest   string
	DeviceID string
	Start    time.Time
	Duration int
	Pieces   []EncounterPiece
}

// EncounterOccurrence is one occurrence of a unit's analysed text that a Read
// span might show. Identity is the occurrence's effective vocabulary identity,
// or nil when it is excluded, ineligible or a speaker label. Key names the
// occurrence in its Book when a surface needs to mark it by occurrence.
type EncounterOccurrence struct {
	Unit     string
	Start    int64
	Surface  string
	Identity *LookupIdentity
	Key      EncounterOccurrenceKey
}

// EncounterOccurrenceKey identifies one occurrence of one Book's current
// analysis by the Book, its unit and its half-open code-point span. A surface
// that lists an analysed occurrence carries these fields, so it can find the
// occurrence's last Encounter.
type EncounterOccurrenceKey struct {
	BookID, UnitID string
	Start, End     int64
}

// EncounterStats is what the learner's reading gave one vocabulary identity
// across all Books. Count is every Encounter, BookCount the Books it was met
// in, First and Last when it was first and last met, and OccurrenceLast when
// each occurrence was last met. The zero value gives no Encounters.
type EncounterStats struct {
	Count          int64
	BookCount      int
	First, Last    time.Time
	OccurrenceLast map[EncounterOccurrenceKey]time.Time
}

// Encounter is one word met while reading: an occurrence that begins inside a
// counting Read span and that the span newly shows. Span.Start is when it was
// shown.
type Encounter struct {
	Occurrence EncounterOccurrence
	Identity   LookupIdentity
	Span       EncounterSpan
}

// DeriveEncounters works out the Encounters that Read spans give. spans must be
// in start order; occurrences are in any order. A span gives Encounters only
// for occurrences whose start offset lies in one of its placed pieces, as a
// half-open range, and only for those the previous counting span of the same
// Document digest does not also show. The previous span constrains a span only
// when it ended at most EncounterNewlyShowsWindow before this one started; any
// Device counts, and a span shorter than MinEncounterSpanDuration is ignored
// both as a source of Encounters and when choosing the previous span. A piece
// outside the analysed text is not in the input, so it shows nothing, and an
// occurrence that begins where a piece ends was cut by the screen edge, so it
// counts on the next screen instead. A span that counts but has no placed
// piece, such as an unplaced or outside-the-text span, is still the previous
// counting span, so the next span counts its text anew. An occurrence with no
// identity gives no Encounter.
func DeriveEncounters(spans []EncounterSpan, occurrences []EncounterOccurrence) []Encounter {
	shows := func(span EncounterSpan, occurrence EncounterOccurrence) bool {
		return slices.ContainsFunc(span.Pieces, func(piece EncounterPiece) bool {
			return piece.Unit == occurrence.Unit && occurrence.Start >= piece.Start && occurrence.Start < piece.End
		})
	}
	// A span finds its occurrences by binary search in a unit's occurrences
	// ordered by start, rather than scanning every occurrence once per span:
	// that scan is quadratic in the text read, which months of reading make
	// minutes long (spec #3261, Further Notes: Performance).
	byUnit := indexEncountersByUnit(occurrences)
	var encounters []Encounter
	previous := make(map[string]EncounterSpan, len(spans))
	previousEnds := make(map[string]time.Time, len(spans))
	var matched []int
	for _, span := range spans {
		if time.Duration(span.Duration)*time.Second < MinEncounterSpanDuration {
			continue
		}
		previousEndsInTime := !previousEnds[span.Digest].Before(span.Start.Add(-EncounterNewlyShowsWindow))
		matched = byUnit.matching(span.Pieces, matched[:0])
		sort.Ints(matched)
		for i, index := range matched {
			if i > 0 && index == matched[i-1] {
				continue
			}
			occurrence := occurrences[index]
			if previousEndsInTime && shows(previous[span.Digest], occurrence) {
				continue
			}
			encounters = append(encounters, Encounter{Occurrence: occurrence, Identity: *occurrence.Identity, Span: span})
		}
		previous[span.Digest] = span
		previousEnds[span.Digest] = span.Start.Add(time.Duration(span.Duration) * time.Second)
	}
	return encounters
}

// indexedEncounterOccurrence is one identified occurrence's start and its
// position in the input, so the derived Encounters keep the input order.
type indexedEncounterOccurrence struct {
	start int64
	index int
}

// encounterIndex holds each unit's identified occurrences ordered by start.
type encounterIndex map[string][]indexedEncounterOccurrence

// indexEncountersByUnit orders the identified occurrences of every unit by
// start. An occurrence with no identity gives no Encounter, whatever a span
// shows, so it needs no index.
func indexEncountersByUnit(occurrences []EncounterOccurrence) encounterIndex {
	byUnit := make(encounterIndex)
	for index, occurrence := range occurrences {
		if occurrence.Identity == nil {
			continue
		}
		byUnit[occurrence.Unit] = append(byUnit[occurrence.Unit], indexedEncounterOccurrence{start: occurrence.Start, index: index})
	}
	for unit := range byUnit {
		list := byUnit[unit]
		sort.Slice(list, func(i, j int) bool {
			if list[i].start != list[j].start {
				return list[i].start < list[j].start
			}
			return list[i].index < list[j].index
		})
	}
	return byUnit
}

// matching appends the input positions of the occurrences that start inside one
// of the pieces, in unit order, to matched.
func (index encounterIndex) matching(pieces []EncounterPiece, matched []int) []int {
	for _, piece := range pieces {
		list := index[piece.Unit]
		first := sort.Search(len(list), func(i int) bool { return list[i].start >= piece.Start })
		for i := first; i < len(list) && list[i].start < piece.End; i++ {
			matched = append(matched, list[i].index)
		}
	}
	return matched
}

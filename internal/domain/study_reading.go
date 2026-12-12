package domain

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// UpcomingMinCount is how often a word must come up in a Started Book's
// upcoming text before it leads the Study stream (spec #3261, tier 2).
const UpcomingMinCount = 2

// UpcomingHorizon is how many word tokens after its Reading position a Book's
// upcoming text holds. It counts the occurrences that count towards Personal
// analyzed-Book occurrences, so punctuation, non-vocabulary and excluded tokens
// do not use it up.
const UpcomingHorizon = 15000

// LookupMinCount is how often a word must be looked up in the language's Books
// before it leads today's frequency order (spec #3261, tier 4). Every resolved
// Lookup counts, with no time window; an unresolved one counts nothing.
const LookupMinCount = 2

// StudyTier is where the New-word stream placed an item (spec #3261). The
// reading tiers lead in order, and tier 5 is today's frequency order.
type StudyTier int

const (
	// StudyTierUpcomingLookedUp is tier 1: upcoming in the Current reading and
	// looked up at least once in any Book of the language.
	StudyTierUpcomingLookedUp StudyTier = 1
	// StudyTierUpcomingCurrent is tier 2: upcoming at least UpcomingMinCount
	// times in the Current reading.
	StudyTierUpcomingCurrent StudyTier = 2
	// StudyTierUpcomingOther is tier 3: upcoming at least UpcomingMinCount
	// times in a non-Current Started Book of the language.
	StudyTierUpcomingOther StudyTier = 3
	// StudyTierLookedUp is tier 4: looked up at least LookupMinCount times in
	// any Book of the language.
	StudyTierLookedUp StudyTier = 4
	// StudyTierFrequency is tier 5: today's frequency order.
	StudyTierFrequency StudyTier = 5
)

// StudyPlacement is where the stream placed one item and the evidence behind its
// New-word reason.
type StudyPlacement struct {
	Tier StudyTier
	// UpcomingCount is the item's count in the upcoming text that placed it.
	UpcomingCount int
	// LookupCount is the item's resolved Lookup count that placed it in tier 1
	// or tier 4.
	LookupCount int
	// BookID is the Book whose upcoming text placed it; empty for a Lookup or
	// a frequency placement.
	BookID string
	// BookLastRead is the tier Book's Last read, nil when it has none or for
	// a placement that names no Book.
	BookLastRead *time.Time
}

// StudyReadToEnd is the exclusive end of a StudyReadRange that runs to the end
// of its Book. A real code-point offset is always far below it.
const StudyReadToEnd int64 = math.MaxInt64

// StudyReadRange is one half-open range of code-point offsets in a Book's
// current analysis: the text from Start up to, not including, End.
type StudyReadRange struct {
	Start int64
	End   int64
}

// StudyBookReadText is the text Study may quote from one Book: its Read text,
// as half-open ranges in the Book's current analysis. A Book with no ranges has
// no Read text, so Study quotes nothing from it (spec #3349).
type StudyBookReadText struct {
	BookID string
	Ranges []StudyReadRange
}

// StudyReadSentence is one sentence of a Book's current analysis, in its unit's
// code-point offsets, with the Book-absolute offset at which the unit starts.
type StudyReadSentence struct {
	// Unit is the unit the sentence belongs to.
	Unit string
	// Start and End are the sentence's half-open offsets in the unit's text.
	Start, End int64
	// BookStart is the Book-absolute offset at which the unit starts, so the
	// sentence is Start+BookStart up to End+BookStart in the Book.
	BookStart int64
}

// StudyReadBook is one Book's input to the Read text rule: its Read spans with
// their placed pieces, and the sentences of its current analysis (spec #3349).
type StudyReadBook struct {
	BookID string
	// Spans are the Book's Read spans. A span counts only when it lasts at
	// least MinEncounterSpanDuration and has at least one placed piece.
	Spans []EncounterSpan
	// Sentences are the sentences of the Book's current analysis.
	Sentences []StudyReadSentence
	// SentenceCount is how many sentences the Book's current analysis holds
	// in all. When every one of them is Read text, the rule covers the whole
	// Book. Zero is unknown: no whole-Book shortcut is taken.
	SentenceCount int
}

// StudyReadTextOf decides each Book's Read text: the sentences its counting
// Read spans cover entirely, taken together across spans (spec #3349, ADR 0159).
// A counting span is placed and lasts at least MinEncounterSpanDuration. The
// rule ignores the Book's bucket and Reading position, and a Book with no
// counting span has no Read text. One pure rule gives every reader the same
// answer.
func StudyReadTextOf(books []StudyReadBook) []StudyBookReadText {
	readText := make([]StudyBookReadText, 0, len(books))
	for _, book := range books {
		readText = append(readText, StudyBookReadText{BookID: book.BookID, Ranges: readTextRanges(book)})
	}
	return readText
}

// readTextRanges is the Read text of one Book: the union of its counting spans'
// pieces, tested against each sentence.
func readTextRanges(book StudyReadBook) []StudyReadRange {
	pieces := StudyReadPieces(book.Spans)
	ranges := make([]StudyReadRange, 0, len(book.Sentences))
	covered := 0
	for _, sentence := range book.Sentences {
		if readTextCovers(pieces[sentence.Unit], sentence.Start, sentence.End) {
			covered++
			ranges = append(ranges, StudyReadRange{
				Start: sentence.BookStart + sentence.Start,
				End:   sentence.BookStart + sentence.End,
			})
		}
	}
	if book.SentenceCount > 0 && covered == book.SentenceCount {
		// Every sentence of the Book is Read text, so no quotable text lies
		// outside it. The whole-Book range lets a reader skip the offset check.
		return []StudyReadRange{{Start: 0, End: StudyReadToEnd}}
	}
	return mergeStudyReadRanges(ranges)
}

// StudyReadPieces is what a Book's counting Read spans cover, per unit: the
// union of their placed pieces, merged where they overlap or adjoin, in the
// unit's offsets. A sentence is Read text exactly when it lies inside one of
// its unit's ranges, so a reader asking about a few sentences can test them
// alone (#3828).
func StudyReadPieces(spans []EncounterSpan) map[string][]StudyReadRange {
	pieces := make(map[string][]StudyReadRange)
	for _, span := range spans {
		if time.Duration(span.Duration)*time.Second < MinEncounterSpanDuration {
			continue
		}
		for _, piece := range span.Pieces {
			if piece.End <= piece.Start {
				continue
			}
			pieces[piece.Unit] = append(pieces[piece.Unit], StudyReadRange{Start: piece.Start, End: piece.End})
		}
	}
	for unit := range pieces {
		pieces[unit] = mergeStudyReadRanges(pieces[unit])
	}
	return pieces
}

// readTextCovers reports whether a half-open sentence range lies inside one of
// the merged Read text ranges.
func readTextCovers(ranges []StudyReadRange, start, end int64) bool {
	for _, read := range ranges {
		if start >= read.Start && end <= read.End {
			return true
		}
	}
	return false
}

// mergeStudyReadRanges sorts half-open ranges and merges the overlapping or
// adjacent ones, so coverage is one range wherever it is contiguous.
func mergeStudyReadRanges(ranges []StudyReadRange) []StudyReadRange {
	if len(ranges) == 0 {
		return nil
	}
	slices.SortFunc(ranges, func(a, b StudyReadRange) int {
		if c := cmp.Compare(a.Start, b.Start); c != 0 {
			return c
		}
		return cmp.Compare(a.End, b.End)
	})
	merged := ranges[:1]
	for _, read := range ranges[1:] {
		last := &merged[len(merged)-1]
		if read.Start <= last.End {
			if read.End > last.End {
				last.End = read.End
			}
			continue
		}
		merged = append(merged, read)
	}
	return merged
}

// StudyAnalysisRef identifies one Book's current analysis, as a waiting item's
// reading evidence records it.
type StudyAnalysisRef struct {
	BookID, AnalysisRunID, CorpusID string
}

// StudyReadingEvidenceFingerprint identifies the reading evidence a waiting item
// was tried against: every Book's Read text and the current analyses of the
// language's Books. A later plan tries the item again only when this differs
// (spec #3261, issue #3314). Order does not matter, so the same reading state
// always gives the same fingerprint.
func StudyReadingEvidenceFingerprint(readText []StudyBookReadText, analyses []StudyAnalysisRef) string {
	lines := make([]string, 0, len(readText)+len(analyses))
	for _, book := range readText {
		for _, read := range book.Ranges {
			lines = append(lines, fmt.Sprintf("read|%s|%d|%d", book.BookID, read.Start, read.End))
		}
	}
	for _, analysis := range analyses {
		lines = append(lines, fmt.Sprintf("analysis|%s|%s|%s", analysis.BookID, analysis.AnalysisRunID, analysis.CorpusID))
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

// StudyMaterialPosition is where a current Study material's introducing
// occurrence sits in its Book's reading order, so Study can keep it in Read
// text (spec #3261, #3349).
type StudyMaterialPosition struct {
	BookID string
	// BookStartOffset is the occurrence's Book-absolute offset.
	BookStartOffset int64
}

// StudyReadTextRestrictsBook reports whether a listed Book's Read text leaves
// text outside it. A Book absent from the Read text restricts all of it: the
// store lists every Book it can quote, and a Book it does not list has no Read
// text, so Study may quote nothing from it (spec #3349).
func StudyReadTextRestrictsBook(readText []StudyBookReadText, bookID string) bool {
	for _, book := range readText {
		if book.BookID == bookID {
			return !readTextCoversWholeBook(book)
		}
	}
	return true
}

// readTextCoversWholeBook reports whether one Book's Read text is the whole
// Book.
func readTextCoversWholeBook(book StudyBookReadText) bool {
	for _, read := range book.Ranges {
		if read.Start <= 0 && read.End >= StudyReadToEnd {
			return true
		}
	}
	return false
}

// InStudyReadText reports whether an offset in a Book lies in the Book's Read
// text. A Book with no range covering the offset, including a Book absent from
// the Read text, is not Read text: Study must not quote it (spec #3349).
func InStudyReadText(readText []StudyBookReadText, bookID string, offset int64) bool {
	for _, book := range readText {
		if book.BookID != bookID {
			continue
		}
		for _, read := range book.Ranges {
			if offset >= read.Start && offset < read.End {
				return true
			}
		}
		return false
	}
	return false
}

// StudyBookUpcoming is one Started Book's upcoming word counts and its Last
// read, the facts tier 3 ranks and names a word by (spec #3261).
type StudyBookUpcoming struct {
	BookID string
	// LastRead is the Book's Last read, nil when it has none.
	LastRead *time.Time
	// Counts is each word's count in the Book's upcoming text.
	Counts map[StudyItem]int
}

// StudyReadingSignals are the reading facts that place new words in tiers. They
// are read from the store and order the stream without reading any stored state
// here. Read text is not one of them: a caller that needs it reads it on its
// own (StudyReadText), so a New-word reason never pays for it (#3452).
type StudyReadingSignals struct {
	// CurrentBookID is the Current reading in the Study language, empty when
	// there is none or it is in another language.
	CurrentBookID string
	// UpcomingCurrent is each word's count in the Current reading's upcoming
	// text.
	UpcomingCurrent map[StudyItem]int
	// UpcomingOther is every Started Book in the Study language other than the
	// Current reading, with its upcoming counts. It is empty when the language
	// has no Started Books.
	UpcomingOther []StudyBookUpcoming
	// UpcomingForms is, for each word, the forms it takes in the Started Books'
	// upcoming text and each Book's count: whether the Current reading or
	// another Book. It is read for the Review-context ranking (ADR 0157 §4 step
	// 2) and to name a Distinct form Keep going would show (ADR 0165 decision
	// 4), and stored nowhere.
	UpcomingForms map[StudyItem]StudyUpcomingFormSet
	// LookupCounts is each word's resolved Lookup count across every Book of
	// the language, with no time window. An unresolved Lookup, a stale
	// resolution and one that resolves to another identity count nothing.
	LookupCounts map[StudyItem]int
}

// StudyPlacementOf is where the signals place one item: tier 1 when a word comes
// up in the Current reading and was looked up at least once in the language,
// tier 2 when it comes up at least UpcomingMinCount times there, tier 3 when it
// does in another Started Book of the language, then tier 4 when it was looked up
// at least LookupMinCount times in the language, otherwise today's frequency
// tier. A word in an earlier tier stays there. A tier 5 placement shows no
// New-word reason.
func StudyPlacementOf(item StudyItem, signals StudyReadingSignals) StudyPlacement {
	if item.IsIdiom() {
		return StudyPlacement{Tier: StudyTierFrequency}
	}
	if signals.CurrentBookID != "" {
		upcoming := signals.UpcomingCurrent[item]
		lookups := signals.LookupCounts[item]
		if upcoming > 0 && lookups > 0 {
			return StudyPlacement{
				Tier:          StudyTierUpcomingLookedUp,
				UpcomingCount: upcoming,
				LookupCount:   lookups,
				BookID:        signals.CurrentBookID,
			}
		}
		if upcoming >= UpcomingMinCount {
			return StudyPlacement{Tier: StudyTierUpcomingCurrent, UpcomingCount: upcoming, BookID: signals.CurrentBookID}
		}
	}
	if placement, ok := upcomingOtherPlacement(item, signals.CurrentBookID, signals.UpcomingOther); ok {
		return placement
	}
	if count := signals.LookupCounts[item]; count >= LookupMinCount {
		return StudyPlacement{Tier: StudyTierLookedUp, LookupCount: count}
	}
	return StudyPlacement{Tier: StudyTierFrequency}
}

// upcomingOtherPlacement is the tier-3 placement of a word: the other Started
// Book whose upcoming text holds it most often, at least UpcomingMinCount times.
// The Current reading takes no part here, even if a caller sends its counts. A
// tie between Books goes to the later Last read; an equal Last read to the lower
// Book ID, so the named Book does not depend on map or read order.
func upcomingOtherPlacement(item StudyItem, current string, books []StudyBookUpcoming) (StudyPlacement, bool) {
	var best StudyPlacement
	found := false
	for _, book := range books {
		if book.BookID == current {
			continue
		}
		count := book.Counts[item]
		if count < UpcomingMinCount {
			continue
		}
		if found && !upcomingBookBefore(book, count, best) {
			continue
		}
		best = StudyPlacement{Tier: StudyTierUpcomingOther, UpcomingCount: count, BookID: book.BookID, BookLastRead: book.LastRead}
		found = true
	}
	return best, found
}

// upcomingBookBefore reports whether a Book with count beats the best placement
// so far: more occurrences first, then the later Last read, then the lower Book
// ID.
func upcomingBookBefore(book StudyBookUpcoming, count int, best StudyPlacement) bool {
	if count != best.UpcomingCount {
		return count > best.UpcomingCount
	}
	if book.LastRead != nil && best.BookLastRead != nil && !book.LastRead.Equal(*best.BookLastRead) {
		return book.LastRead.After(*best.BookLastRead)
	}
	if (book.LastRead == nil) != (best.BookLastRead == nil) {
		return book.LastRead != nil
	}
	return book.BookID < best.BookID
}

// StudyOrder is the ordered stream with where each item was placed.
type StudyOrder struct {
	Candidates []StudyCandidate
	// Placements is each candidate's placement by item.
	Placements map[StudyItem]StudyPlacement
}

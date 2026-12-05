package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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

// StudyUnreadPart is where one Started Book's unread part starts, in reading
// order. Study material is never prepared from it: a new word or Idiom waits
// until its Reading position moves past a passing sentence (spec #3261).
type StudyUnreadPart struct {
	BookID string
	// StartBookOffset is the Book-absolute offset of the first unread token.
	StartBookOffset int64
}

// StudyAnalysisRef identifies one Book's current analysis, as a waiting item's
// reading evidence records it.
type StudyAnalysisRef struct {
	BookID, AnalysisRunID, CorpusID string
}

// StudyReadingEvidenceFingerprint identifies the reading evidence a waiting item
// was tried against: the Started Books' unread-part starts and the current
// analyses of the language's Books. A later plan tries the item again only when
// this differs (spec #3261, issue #3314). Order does not matter, so the same
// reading state always gives the same fingerprint.
func StudyReadingEvidenceFingerprint(unread []StudyUnreadPart, analyses []StudyAnalysisRef) string {
	lines := make([]string, 0, len(unread)+len(analyses))
	for _, part := range unread {
		lines = append(lines, fmt.Sprintf("unread|%s|%d", part.BookID, part.StartBookOffset))
	}
	for _, analysis := range analyses {
		lines = append(lines, fmt.Sprintf("analysis|%s|%s|%s", analysis.BookID, analysis.AnalysisRunID, analysis.CorpusID))
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

// StudyMaterialPosition is where a current Study material's introducing
// occurrence sits in its Book's reading order, so Study can keep it out of a
// Started Book's unread part (spec #3261).
type StudyMaterialPosition struct {
	BookID string
	// BookStartOffset is the occurrence's Book-absolute offset.
	BookStartOffset int64
}

// UnreadStudyOffset reports whether an offset in a Book lies at or after the
// Book's unread-part start. A Book absent from the parts is unrestricted: On
// hold, Read and To Read Books are unaffected (spec #3261).
func UnreadStudyOffset(unread []StudyUnreadPart, bookID string, offset int64) bool {
	for _, part := range unread {
		if part.BookID == bookID && offset >= part.StartBookOffset {
			return true
		}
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
// here.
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
	// upcoming text, whether the Current reading or another Book. It is read
	// for the Review-context ranking (ADR 0157 §4 step 2) and stored nowhere.
	UpcomingForms map[StudyItem]StudyUpcomingFormSet
	// LookupCounts is each word's resolved Lookup count across every Book of
	// the language, with no time window. An unresolved Lookup, a stale
	// resolution and one that resolves to another identity count nothing.
	LookupCounts map[StudyItem]int
	// Unread are every Started Book's unread-part start, whether or not it has
	// an anchor.
	Unread []StudyUnreadPart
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

package domain

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The Primer span constants are how many word tokens of a Book's upcoming text
// a Primer word may come up in: the stretch of reading ahead a Primer session
// covers (ADR 0190 §2). They count the occurrences Upcoming text counts, so
// punctuation, non-vocabulary and excluded tokens do not use them up. The page
// labels assume 250 word tokens a page.
const (
	// PrimerSpanShort is about 10 pages of reading ahead.
	PrimerSpanShort = 2500
	// PrimerSpanDefault is about 25 pages, and is the span a Primer session
	// starts with.
	PrimerSpanDefault = 6000
	// PrimerSpanLong is about 60 pages: the whole Upcoming text.
	PrimerSpanLong = 15000
)

// studyPrimerWordsPerPage is how many word tokens a page is taken to hold when
// a span is labelled by approximate pages (ADR 0190 §2).
const studyPrimerWordsPerPage = 250

// StudyPrimerSpans are the spans a Primer session may cover, in the order the
// picker offers them: short, default, long (ADR 0190 §2).
var StudyPrimerSpans = []int{PrimerSpanShort, PrimerSpanDefault, PrimerSpanLong}

// StudyPrimerSpanPages is a span's approximate page count at 250 word tokens a
// page, rounded to the nearest five so the labels read about 10, 25 and 60
// (ADR 0190 §2).
func StudyPrimerSpanPages(span int) int {
	pages := span / studyPrimerWordsPerPage
	return max(5, (pages+2)/5*5)
}

// ParseStudyPrimerSpan reads the span a Primer form posted. Only the three named
// spans are offered, so any other value is rejected rather than clamped
// (ADR 0190 §2).
func ParseStudyPrimerSpan(text string) (int, bool) {
	span, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || !slices.Contains(StudyPrimerSpans, span) {
		return 0, false
	}
	return span, true
}

// PrimerBatchSize is how many Primer words one Primer batch holds (ADR 0178 §4).
const PrimerBatchSize = 10

// PrimerBatchesPerDay is how many Primer batches a Study day offers (ADR 0178
// §4).
const PrimerBatchesPerDay = 2

// PrimerPreparationTarget is how many Primer words in stream order Study keeps
// material prepared for: about one Study day's Primer offer, so preparation
// stays one day ahead and no further (ADR 0178 §6).
const PrimerPreparationTarget = PrimerBatchSize * PrimerBatchesPerDay

// StudyPrimerSignal is one word's facts within the Primer span: how often it
// comes up there and the position of its first occurrence, as the zero-based
// index of the word token from the start of the span. The position orders
// words that come up equally often, the soonest first.
type StudyPrimerSignal struct {
	Count int
	First int
}

// StudyPrimerSignals are the Primer-span facts of one language's Primer
// source Book, with the source itself so a caller can tell a word's attempt
// against them apart from one against other reading. Source.BookID is empty
// when the language has no Primer source Book, and Words is empty when that
// Book has no current analysed upcoming text.
type StudyPrimerSignals struct {
	Source StudyPrimerSource
	Words  map[StudyItem]StudyPrimerSignal
}

// StudyPrimerBook is one Started Book that could supply Primer words, with the
// Last read that decides which Book the language reads most recently.
type StudyPrimerBook struct {
	BookID   string
	LastRead *time.Time
}

// StudyPrimerSourceBook picks the Book a language's Primer words come from: its
// Current reading when that is in the language, otherwise the Started Book read
// most recently (ADR 0178 §3, ADR 0156). It reports the empty Book when the
// language has no Started Book, so the language has no Primer words. A tie
// between equal Last reads goes to the lower Book ID, so the choice does not
// depend on read order.
func StudyPrimerSourceBook(current string, started []StudyPrimerBook) string {
	if current != "" {
		return current
	}
	best := ""
	var bestBook StudyPrimerBook
	for _, book := range started {
		if best == "" || primerBookBefore(book, bestBook) {
			best, bestBook = book.BookID, book
		}
	}
	return best
}

// primerBookBefore reports whether a is read more recently than b for the Primer
// source: a known Last read before an unknown one, a later one first, and the
// lower Book ID when they are equal.
func primerBookBefore(a, b StudyPrimerBook) bool {
	switch {
	case a.LastRead == nil && b.LastRead == nil:
		return a.BookID < b.BookID
	case a.LastRead == nil:
		return false
	case b.LastRead == nil:
		return true
	case !a.LastRead.Equal(*b.LastRead):
		return a.LastRead.After(*b.LastRead)
	default:
		return a.BookID < b.BookID
	}
}

// StudyPrimerSource is the Book a language's Primer words come from and where
// its upcoming text starts: the Book-absolute offset and the sentence ordinal a
// token read resumes at. BookID is empty when the language has no Primer source
// Book; StartOffset and StartSentence are zero then.
type StudyPrimerSource struct {
	BookID        string
	StartOffset   int64
	StartSentence int64
}

// StudyPrimerFacts are the facts Primer selection reads. It reads no stored
// state: the caller supplies every fact, and an absent fact excludes nothing.
// The eligibility rules are ADR 0178 §3.
type StudyPrimerFacts struct {
	// Signals is the Primer source Book's span of counts and first
	// occurrences.
	Signals StudyPrimerSignals
	// Occurrences is each word's count across the language's Books, the first
	// key of ADR 0156's tier-5 order. A missing word counts zero.
	Occurrences map[StudyItem]int64
	// Met names the identities the learner has met while reading, in any Book
	// of the language.
	Met map[StudyItem]bool
	// LookedUp names the identities with a resolved Lookup. An unresolved
	// Lookup counts nothing.
	LookedUp map[StudyItem]bool
	// TooRare names the words below the Study frequency floor (ADR 0160).
	TooRare map[StudyItem]bool
	// InStudy, Held and Discarded name the words Study may not prime: a word
	// with Study progress, one an open Wrong-word report holds, and one the
	// learner discarded (ADR 0146).
	InStudy, Held, Discarded map[StudyItem]bool
	// Retired names the words a Primer card answered Got it at its first
	// showing (ADR 0178 §5).
	Retired map[StudyItem]bool
	// AlreadyKnown names the words a Primer card first answered Already known.
	// PreScreened is the words among them that are Pre-screened words: no
	// Study progress and no cancelling Lookup (ADR 0190 §5, §10).
	AlreadyKnown map[StudyItem]bool
	PreScreened  map[StudyItem]bool
	// InBatchToday names the words already in a Primer batch on this Study day
	// (ADR 0178 §4).
	InBatchToday map[StudyItem]bool
	// States is each word's current Study material state. A word whose material
	// is unpreparable can never be a Primer word; a word whose material is
	// ready carries that fact to the caller.
	States map[StudyItem]StudyMaterialState
}

// StudyPrimerCardRecord is one of the learner's Primer cards as selection reads
// it: its word, the Study day of the batch it was in, and its first answer. The
// first answer never changes once given (ADR 0178 §7), so it alone decides
// retirement; an empty FirstAnswer is a card the learner left unanswered.
type StudyPrimerCardRecord struct {
	StudyItem
	StudyDay    string
	FirstAnswer StudyPrimerAnswer
}

// StudyPrimerCardFacts are the card-derived inputs Primer selection reads: the
// words retired from priming by a first-showing Got it, the words already in a
// taken batch on the Study day selection is reading for, and the words whose
// card was first answered Already known, which pre-screen them (ADR 0190 §5).
type StudyPrimerCardFacts struct {
	Retired      map[StudyItem]bool
	InBatchToday map[StudyItem]bool
	AlreadyKnown map[StudyItem]bool
}

// StudyPrimerCardFactsOf returns Primer selection's card-derived inputs from the
// learner's Primer cards (ADR 0178 §5, ADR 0190 §5). A word first answered
// Again, or left unanswered, is not retired, so once its day has passed it is
// offered again while it still qualifies; the sets keep a word out of a second
// batch on its own day and name the words whose first answer was Already known.
// Already known is not retirement: it pre-screens the word.
func StudyPrimerCardFactsOf(cards []StudyPrimerCardRecord, studyDay string) StudyPrimerCardFacts {
	facts := StudyPrimerCardFacts{
		Retired:      make(map[StudyItem]bool),
		InBatchToday: make(map[StudyItem]bool),
		AlreadyKnown: make(map[StudyItem]bool),
	}
	for _, card := range cards {
		switch card.FirstAnswer {
		case StudyPrimerAnswerAgain:
			// Again is neither retirement nor a pre-screen.
		case StudyPrimerAnswerGotIt:
			facts.Retired[card.StudyItem] = true
		case StudyPrimerAnswerAlreadyKnown:
			facts.AlreadyKnown[card.StudyItem] = true
		}
		if card.StudyDay == studyDay {
			facts.InBatchToday[card.StudyItem] = true
		}
	}
	return facts
}

// StudyPrimerEvidence is everything Primer selection reads, before it is
// assembled into the fact sets. The preparation lane and Today's offer build it
// from the same reads and turn it into facts the same way
// (StudyPrimerFactsOf), so the two decide from identically built facts.
// StudyDay is the day the cards are read against.
type StudyPrimerEvidence struct {
	Signals    StudyPrimerSignals
	Stream     StudyStream
	Encounters map[LookupIdentity]EncounterStats
	Lookups    map[StudyItem]int64
	TooRare    map[StudyItem]bool
	Progress   []StudyProgress
	Held       []StudyItem
	Discarded  []StudyItem
	Cards      []StudyPrimerCardRecord
	StudyDay   string
	States     map[StudyItem]StudyMaterialState
}

// StudyPrimerFactsOf assembles the fact sets Primer selection reads. An input
// the caller leaves out is absent, so it excludes nothing.
func StudyPrimerFactsOf(evidence StudyPrimerEvidence) StudyPrimerFacts {
	cards := StudyPrimerCardFactsOf(evidence.Cards, evidence.StudyDay)
	inStudy := studyProgressSet(evidence.Progress)
	lookedUp := studyLookedUp(evidence.Lookups)
	return StudyPrimerFacts{
		Signals:      evidence.Signals,
		Occurrences:  studyOccurrences(evidence.Stream),
		Met:          studyMet(evidence.Encounters),
		LookedUp:     lookedUp,
		TooRare:      evidence.TooRare,
		InStudy:      inStudy,
		Held:         studyItemSet(evidence.Held),
		Discarded:    studyItemSet(evidence.Discarded),
		Retired:      cards.Retired,
		AlreadyKnown: cards.AlreadyKnown,
		PreScreened:  studyPreScreenedSet(cards.AlreadyKnown, inStudy, lookedUp),
		InBatchToday: cards.InBatchToday,
		States:       evidence.States,
	}
}

// studyPreScreenedSet is the words among the Already-known answers that are
// Pre-screened words: no Study progress and no resolved Lookup (ADR 0190 §5,
// §10). The rule is single-sourced in StudyPreScreened; every consumer reads
// this set.
func studyPreScreenedSet(alreadyKnown, inStudy, lookedUp map[StudyItem]bool) map[StudyItem]bool {
	preScreened := make(map[StudyItem]bool, len(alreadyKnown))
	for item := range alreadyKnown {
		if StudyPreScreened(StudyPreScreenedFacts{
			AlreadyKnownAnswer: true,
			InStudy:            inStudy[item],
			HasResolvedLookup:  lookedUp[item],
		}) {
			preScreened[item] = true
		}
	}
	return preScreened
}

// studyOccurrences is each candidate's count across the language's Books, the
// first key of ADR 0156's tier-5 order.
func studyOccurrences(stream StudyStream) map[StudyItem]int64 {
	occurrences := make(map[StudyItem]int64, len(stream.Candidates))
	for _, candidate := range stream.Candidates {
		occurrences[candidate.StudyItem] = candidate.Occurrences
	}
	return occurrences
}

// studyMet names the words the learner's reading met at least once.
func studyMet(encounters map[LookupIdentity]EncounterStats) map[StudyItem]bool {
	met := make(map[StudyItem]bool, len(encounters))
	for identity, stats := range encounters {
		if stats.Count > 0 {
			met[WordItem(identity.Language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)] = true
		}
	}
	return met
}

// studyLookedUp names the words with at least one resolved Lookup.
func studyLookedUp(lookups map[StudyItem]int64) map[StudyItem]bool {
	lookedUp := make(map[StudyItem]bool, len(lookups))
	for item, count := range lookups {
		if count > 0 {
			lookedUp[item] = true
		}
	}
	return lookedUp
}

// studyItemSet is the set of the given items.
func studyItemSet(items []StudyItem) map[StudyItem]bool {
	set := make(map[StudyItem]bool, len(items))
	for _, item := range items {
		set[item] = true
	}
	return set
}

// studyProgressSet is the set of the words in study.
func studyProgressSet(progress []StudyProgress) map[StudyItem]bool {
	set := make(map[StudyItem]bool, len(progress))
	for _, item := range progress {
		set[item.StudyItem] = true
	}
	return set
}

// StudyPrimerSourceFingerprint identifies the Primer source a word's preparation
// was tried against: the source Book and where its upcoming text starts. A
// later plan tries the word again only when this differs, so a word with no
// passing upcoming sentence neither holds a place in the Primer window nor is
// scanned on every plan until the reading moves (ADR 0178 §6).
func StudyPrimerSourceFingerprint(source StudyPrimerSource) string {
	return fmt.Sprintf("primer|%s|%d", source.BookID, source.StartOffset)
}

// StudyPrimerTriedWithoutSentence reports whether a word's pending material was
// tried against exactly this Primer source and found no passing upcoming
// sentence. The Primer lane then neither counts the word towards
// PrimerPreparationTarget nor enqueues it until the reading moves. The record is
// no outcome: the material stays pending, so the word is prepared again once
// the source changes or Study prepares it from Read text.
func StudyPrimerTriedWithoutSentence(material StudyMaterial, source StudyPrimerSource) bool {
	return material.State == StudyMaterialPending &&
		material.ReadingEvidenceFingerprint != "" &&
		material.ReadingEvidenceFingerprint == StudyPrimerSourceFingerprint(source)
}

// StudyPrimerWord is one Primer word with the facts behind its rank. Count is
// its count within the Primer span, First the position of its first
// occurrence there, and Occurrences its count across the language's Books.
// Ready reports that its Study material is ready to show.
type StudyPrimerWord struct {
	StudyItem
	Count       int
	First       int
	Occurrences int64
	Ready       bool
}

// StudyPrimerWords returns the ranked Primer words: the words the signals name
// that are never met or looked up, above the frequency floor, not in study,
// held, Discarded or retired, not in a batch today, and whose material is not
// unpreparable. It ranks by count within the Primer span, then by the
// soonest first occurrence, then by ADR 0156's tier-5 order. Words only. The
// slice is empty when the language has no Primer source Book.
func StudyPrimerWords(facts StudyPrimerFacts) []StudyPrimerWord {
	words := make([]StudyPrimerWord, 0, len(facts.Signals.Words))
	for item, signal := range facts.Signals.Words {
		if !studyPrimerEligible(item, facts) {
			continue
		}
		words = append(words, StudyPrimerWord{
			StudyItem: item, Count: signal.Count, First: signal.First,
			Occurrences: facts.Occurrences[item],
			Ready:       facts.States[item] == StudyMaterialReady,
		})
	}
	sort.Slice(words, func(i, j int) bool { return studyPrimerBefore(words[i], words[j]) })
	return words
}

// studyPrimerEligible applies ADR 0178 §3 to one word: it comes up at least
// UpcomingMinCount times in the Primer span, is a word and never an Idiom,
// was never met or looked up, is not below the frequency floor, is not in
// study, held, Discarded, retired or Pre-screened, is not in a batch today, and
// its material is not unpreparable (ADR 0190 §5).
func studyPrimerEligible(item StudyItem, facts StudyPrimerFacts) bool {
	if item.IsIdiom() || facts.Signals.Words[item].Count < UpcomingMinCount {
		return false
	}
	if facts.Met[item] || facts.LookedUp[item] || facts.TooRare[item] {
		return false
	}
	if facts.InStudy[item] || facts.Held[item] || facts.Discarded[item] || facts.Retired[item] || facts.PreScreened[item] || facts.InBatchToday[item] {
		return false
	}
	return facts.States[item] != StudyMaterialUnpreparable
}

// studyPrimerBefore ranks two Primer words: more counts first, then the soonest
// first occurrence, then ADR 0156's tier-5 order (occurrence count, then key).
func studyPrimerBefore(a, b StudyPrimerWord) bool {
	if a.Count != b.Count {
		return a.Count > b.Count
	}
	if a.First != b.First {
		return a.First < b.First
	}
	if a.Occurrences != b.Occurrences {
		return a.Occurrences > b.Occurrences
	}
	return studyKeyBefore(
		StudyCandidate{StudyItem: a.StudyItem},
		StudyCandidate{StudyItem: b.StudyItem},
	)
}

// StudyPrimerSessionItems returns the cards a Primer session holds: every ready
// ranked Primer word, in rank order, with its material. There is no size cap
// (ADR 0190 §3); a word whose material is not ready yet is left for a later
// session. The slice is empty when the span holds no ready word.
func StudyPrimerSessionItems(words []StudyPrimerWord, material []StudyMaterial) []StudyBatchItem {
	ready := make(map[StudyItem]string, len(material))
	for _, item := range material {
		if item.State == StudyMaterialReady {
			ready[item.StudyItem] = item.ID
		}
	}
	items := make([]StudyBatchItem, 0, len(words))
	for _, word := range words {
		id, ok := ready[word.StudyItem]
		if !word.Ready || !ok {
			continue
		}
		items = append(items, StudyBatchItem{StudyItem: word.StudyItem, MaterialID: id})
	}
	return items
}

// StudyPrimerTargets returns the first PrimerPreparationTarget ranked words:
// the window one Study day's Primer offer sits in.
func StudyPrimerTargets(words []StudyPrimerWord) []StudyPrimerWord {
	if len(words) <= PrimerPreparationTarget {
		return words
	}
	return words[:PrimerPreparationTarget]
}

package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// upcomingSignals is the Current reading in "book-current" with the given
// upcoming counts by lemma.
func upcomingSignals(counts map[string]int) StudyReadingSignals {
	upcoming := make(map[StudyItem]int, len(counts))
	for lemma, count := range counts {
		upcoming[studyID(lemma)] = count
	}
	return StudyReadingSignals{CurrentBookID: "book-current", UpcomingCurrent: upcoming}
}

// lookupSignals is the language-wide Lookup counts by lemma, with no Current
// reading.
func lookupSignals(counts map[string]int) StudyReadingSignals {
	lookups := make(map[StudyItem]int, len(counts))
	for lemma, count := range counts {
		lookups[studyID(lemma)] = count
	}
	return StudyReadingSignals{LookupCounts: lookups}
}

func orderedLemmas(ordered []StudyCandidate) []string {
	lemmas := make([]string, len(ordered))
	for i, candidate := range ordered {
		lemmas[i] = candidate.CanonicalLemma
	}
	return lemmas
}

func TestOrderStudyStreamLeadsWithWordsUpcomingInTheCurrentReading(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 1},
		{StudyItem: studyID("beta"), Occurrences: 1},
		{StudyItem: studyID("gamma"), Occurrences: 1},
		{StudyItem: studyID("delta"), Occurrences: 100},
	}
	signals := upcomingSignals(map[string]int{"beta": 3, "alpha": 2, "gamma": 1})
	input := append([]StudyCandidate(nil), candidates...)

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, []string{"beta", "alpha", "delta", "gamma"}, orderedLemmas(order.Candidates),
		"a word upcoming at least twice leads by its count; one upcoming once stays in frequency order")
	assert.Equal(t, candidates, input, "the input slice is not reordered")
}

func TestOrderStudyStreamReportsTheTierAndItsEvidence(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 1},
		{StudyItem: studyID("beta"), Occurrences: 1},
		{StudyItem: studyID("gamma"), Occurrences: 100},
	}
	signals := upcomingSignals(map[string]int{"beta": UpcomingMinCount, "gamma": 1})

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, StudyPlacement{Tier: StudyTierUpcomingCurrent, UpcomingCount: UpcomingMinCount, BookID: "book-current"}, order.Placements[studyID("beta")])
	assert.Equal(t, StudyPlacement{Tier: StudyTierFrequency}, order.Placements[studyID("alpha")])
	assert.Equal(t, StudyPlacement{Tier: StudyTierFrequency}, order.Placements[studyID("gamma")],
		"one upcoming occurrence is below the threshold")
}

func TestOrderStudyStreamLeavesIdiomsOutOfTheReadingTiers(t *testing.T) {
	idiom := IdiomItem("de", "ins gras beissen")
	signals := StudyReadingSignals{CurrentBookID: "book-current", UpcomingCurrent: map[StudyItem]int{idiom: 5}}

	order := OrderStudyStream([]StudyCandidate{{StudyItem: idiom, Occurrences: 100}}, signals)

	assert.Equal(t, StudyPlacement{Tier: StudyTierFrequency}, order.Placements[idiom],
		"Idioms keep today's order whatever the reading")
}

func TestOrderStudyStreamTiersOnlyInTheCurrentReadingsLanguage(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 1},
		{StudyItem: studyID("beta"), Occurrences: 2},
	}
	// A Current reading in another language contributes no signals here; the
	// counts belong to it, not to this language's words.
	signals := StudyReadingSignals{UpcomingCurrent: map[StudyItem]int{
		WordItem("it", "alpha", "NOUN", ""): 5,
	}}

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, []string{"beta", "alpha"}, orderedLemmas(order.Candidates),
		"without a Current reading in this language the frequency order stands")
	assert.Equal(t, StudyPlacement{Tier: StudyTierFrequency}, order.Placements[studyID("alpha")])
}

func TestStudyPlacementOfUsesTheSameRuleAsTheOrder(t *testing.T) {
	signals := upcomingSignals(map[string]int{"beta": 2})
	require.Equal(t, StudyTierUpcomingCurrent, StudyPlacementOf(studyID("beta"), signals).Tier)
	assert.Equal(t, StudyTierFrequency, StudyPlacementOf(studyID("beta"), StudyReadingSignals{}).Tier,
		"a word with no Current reading in its language has no reading tier")
	assert.Equal(t, StudyTierFrequency, StudyPlacementOf(IdiomItem("de", "beta"), signals).Tier)
}

func TestOrderStudyStreamLeadsWithWordsLookedUpRepeatedly(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 1},
		{StudyItem: studyID("beta"), Occurrences: 1},
		{StudyItem: studyID("gamma"), Occurrences: 100},
	}
	signals := lookupSignals(map[string]int{"alpha": 1, "beta": LookupMinCount})

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, []string{"beta", "gamma", "alpha"}, orderedLemmas(order.Candidates),
		"a word looked up at least twice leads, one looked up once stays in frequency order")
	assert.Equal(t, StudyPlacement{Tier: StudyTierLookedUp, LookupCount: LookupMinCount}, order.Placements[studyID("beta")],
		"the placement carries the Lookup count as its evidence")
	assert.Equal(t, StudyPlacement{Tier: StudyTierFrequency}, order.Placements[studyID("alpha")])
	assert.Equal(t, StudyPlacement{Tier: StudyTierFrequency}, order.Placements[studyID("gamma")])
}

func TestOrderStudyStreamRanksLookedUpWordsByCountThenFrequency(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 1},
		{StudyItem: studyID("beta"), Occurrences: 1},
		{StudyItem: studyID("gamma"), Occurrences: 1},
		{StudyItem: studyID("delta"), Occurrences: 100},
	}
	signals := lookupSignals(map[string]int{"alpha": 2, "beta": 5, "gamma": 3})

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, []string{"beta", "gamma", "alpha", "delta"}, orderedLemmas(order.Candidates),
		"tier 4 ranks by Lookup count, then the tier's words come before every frequency-order word")
}

func TestOrderStudyStreamKeepsAnUpcomingWordAheadOfALookedUpOne(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 1},
		{StudyItem: studyID("beta"), Occurrences: 1},
	}
	signals := StudyReadingSignals{
		CurrentBookID:   "book-current",
		UpcomingCurrent: map[StudyItem]int{studyID("alpha"): UpcomingMinCount},
		LookupCounts:    map[StudyItem]int{studyID("beta"): 2},
	}

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, []string{"alpha", "beta"}, orderedLemmas(order.Candidates))
	assert.Equal(t, StudyPlacement{Tier: StudyTierUpcomingCurrent, UpcomingCount: UpcomingMinCount, BookID: "book-current"}, order.Placements[studyID("alpha")],
		"a word upcoming in the Current reading stays in tier 2 above a looked-up word")
	assert.Equal(t, StudyPlacement{Tier: StudyTierLookedUp, LookupCount: 2}, order.Placements[studyID("beta")])
}

func TestOrderStudyStreamLeadsWithLookedUpUpcomingWords(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 1},
		{StudyItem: studyID("beta"), Occurrences: 1},
		{StudyItem: studyID("gamma"), Occurrences: 100},
		{StudyItem: studyID("delta"), Occurrences: 100},
	}
	signals := upcomingSignals(map[string]int{"alpha": 1, "beta": UpcomingMinCount})
	signals.LookupCounts = map[StudyItem]int{studyID("alpha"): 1}

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, []string{"alpha", "beta", "delta", "gamma"}, orderedLemmas(order.Candidates),
		"one upcoming occurrence and one Lookup lead a tier-2 word and frequency order")
	assert.Equal(t, StudyPlacement{Tier: StudyTierUpcomingLookedUp, UpcomingCount: 1, LookupCount: 1, BookID: "book-current"},
		order.Placements[studyID("alpha")], "tier 1 carries both counts and names the Current reading")
	assert.Equal(t, StudyPlacement{Tier: StudyTierUpcomingCurrent, UpcomingCount: UpcomingMinCount, BookID: "book-current"},
		order.Placements[studyID("beta")], "one upcoming occurrence without a Lookup is not tier 1")
}

func TestOrderStudyStreamRanksTierOneByUpcomingCountThenFrequency(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 1},
		{StudyItem: studyID("beta"), Occurrences: 1},
		{StudyItem: studyID("gamma"), Occurrences: 10},
		{StudyItem: studyID("delta"), Occurrences: 100},
	}
	signals := upcomingSignals(map[string]int{"alpha": 2, "beta": 5, "gamma": 2})
	signals.LookupCounts = map[StudyItem]int{studyID("alpha"): 1, studyID("beta"): 3, studyID("gamma"): 2}

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, []string{"beta", "gamma", "alpha", "delta"}, orderedLemmas(order.Candidates),
		"tier 1 ranks by upcoming count; an equal count falls back to frequency, not to Lookup count")
}

func TestOrderStudyStreamLeavesALookedUpWordUpcomingOnlyInAnotherBookOutOfTierOne(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 1},
		{StudyItem: studyID("beta"), Occurrences: 1},
	}
	signals := StudyReadingSignals{
		CurrentBookID: "book-current",
		UpcomingOther: []StudyBookUpcoming{
			otherSignals("book-other", nil, map[string]int{"alpha": UpcomingMinCount, "beta": 1}),
		},
		LookupCounts: map[StudyItem]int{studyID("alpha"): 1, studyID("beta"): LookupMinCount},
	}

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, StudyPlacement{Tier: StudyTierUpcomingOther, UpcomingCount: UpcomingMinCount, BookID: "book-other"},
		order.Placements[studyID("alpha")], "a Lookup qualifies tier 1 only in the Current reading")
	assert.Equal(t, StudyPlacement{Tier: StudyTierLookedUp, LookupCount: LookupMinCount},
		order.Placements[studyID("beta")], "a word upcoming once in another Book falls back to its Lookup count")
}

func TestTierOneIsTheFirstReadingTier(t *testing.T) {
	assert.Equal(t, StudyTierUpcomingLookedUp, StudyTier(1))
}

func TestOrderStudyStreamLeavesIdiomsOutOfTheLookupTier(t *testing.T) {
	idiom := IdiomItem("de", "ins gras beissen")
	signals := StudyReadingSignals{LookupCounts: map[StudyItem]int{idiom: 5}}

	order := OrderStudyStream([]StudyCandidate{{StudyItem: idiom, Occurrences: 100}}, signals)

	assert.Equal(t, StudyPlacement{Tier: StudyTierFrequency}, order.Placements[idiom],
		"Lookup counts are per position, so an Idiom keeps today's order")
}

func TestLookupTierAndThresholdAreNamedConstants(t *testing.T) {
	assert.Equal(t, 2, LookupMinCount)
	assert.Equal(t, StudyTierLookedUp, StudyTier(4))
}

func TestUpcomingHorizonAndThresholdAreNamedConstants(t *testing.T) {
	assert.Equal(t, 2, UpcomingMinCount)
	assert.Equal(t, 15000, UpcomingHorizon)
}

// otherSignals is one other Started Book's upcoming counts by lemma, and its
// Last read when one is given.
func otherSignals(bookID string, lastRead *time.Time, counts map[string]int) StudyBookUpcoming {
	upcoming := make(map[StudyItem]int, len(counts))
	for lemma, count := range counts {
		upcoming[studyID(lemma)] = count
	}
	return StudyBookUpcoming{BookID: bookID, LastRead: lastRead, Counts: upcoming}
}

func TestOrderStudyStreamPutsOtherStartedBooksUpcomingWordsAfterTheCurrentReading(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 100},
		{StudyItem: studyID("beta"), Occurrences: 1},
		{StudyItem: studyID("gamma"), Occurrences: 100},
		{StudyItem: studyID("delta"), Occurrences: 50},
	}
	signals := upcomingSignals(map[string]int{"alpha": 3})
	signals.UpcomingOther = []StudyBookUpcoming{otherSignals("book-other", nil, map[string]int{"beta": 4, "gamma": 1})}

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, []string{"alpha", "beta", "gamma", "delta"}, orderedLemmas(order.Candidates),
		"a tier-2 word leads, then tier 3 despite few occurrences, then frequency order; one upcoming occurrence is no tier")
	assert.Equal(t, StudyPlacement{Tier: StudyTierUpcomingOther, UpcomingCount: 4, BookID: "book-other"}, order.Placements[studyID("beta")])
}

func TestOrderStudyStreamRanksOtherBooksByTheLargestCountInOneBook(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 100},
		{StudyItem: studyID("beta"), Occurrences: 100},
	}
	signals := StudyReadingSignals{UpcomingOther: []StudyBookUpcoming{
		otherSignals("book-one", nil, map[string]int{"alpha": 2}),
		otherSignals("book-two", nil, map[string]int{"alpha": 2, "beta": 3}),
	}}

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, []string{"beta", "alpha"}, orderedLemmas(order.Candidates),
		"beta's three in one Book beat alpha's two plus two across two Books")
	assert.Equal(t, "book-two", order.Placements[studyID("beta")].BookID)
}

func TestOrderStudyStreamNamesTheLaterReadTierBookButBreaksTiesByFrequency(t *testing.T) {
	earlier := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	later := earlier.Add(48 * time.Hour)
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 100},
		{StudyItem: studyID("beta"), Occurrences: 100},
	}
	// alpha is upcoming three times in two Books; the later-read one names its
	// placement. beta's count is equal, so the order between the words is
	// today's frequency order, not the Books' Last reads.
	signals := StudyReadingSignals{UpcomingOther: []StudyBookUpcoming{
		otherSignals("book-earlier", &earlier, map[string]int{"alpha": 3}),
		otherSignals("book-later", &later, map[string]int{"alpha": 3}),
		otherSignals("book-other", &earlier, map[string]int{"beta": 3}),
	}}

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, []string{"alpha", "beta"}, orderedLemmas(order.Candidates),
		"equal upcoming counts fall back to frequency order")
	assert.Equal(t, StudyPlacement{Tier: StudyTierUpcomingOther, UpcomingCount: 3, BookID: "book-later", BookLastRead: &later},
		order.Placements[studyID("alpha")], "the Book read more recently names the placement")
}

func TestOrderStudyStreamKeepsATierTwoWordInTierTwo(t *testing.T) {
	candidates := []StudyCandidate{{StudyItem: studyID("alpha"), Occurrences: 1}}
	signals := upcomingSignals(map[string]int{"alpha": 2})
	signals.UpcomingOther = []StudyBookUpcoming{otherSignals("book-other", nil, map[string]int{"alpha": 9})}

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, StudyPlacement{Tier: StudyTierUpcomingCurrent, UpcomingCount: 2, BookID: "book-current"},
		order.Placements[studyID("alpha")], "tier 2 wins over a larger count in another Book")
}

func TestOrderStudyStreamNeverUsesTheCurrentReadingAsAnotherBook(t *testing.T) {
	candidates := []StudyCandidate{{StudyItem: studyID("alpha"), Occurrences: 1}}
	signals := upcomingSignals(nil)
	signals.UpcomingOther = []StudyBookUpcoming{otherSignals("book-current", nil, map[string]int{"alpha": 5})}

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, StudyPlacement{Tier: StudyTierFrequency}, order.Placements[studyID("alpha")],
		"the Current reading is tier-2 territory, never another Started Book")
}

func TestOrderStudyStreamTiersEveryStartedBookWhenTheCurrentReadingIsInAnotherLanguage(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 100},
		{StudyItem: studyID("beta"), Occurrences: 1},
	}
	signals := StudyReadingSignals{UpcomingOther: []StudyBookUpcoming{
		otherSignals("book-started", nil, map[string]int{"beta": 2}),
	}}

	order := OrderStudyStream(candidates, signals)

	assert.Equal(t, []string{"beta", "alpha"}, orderedLemmas(order.Candidates),
		"with no Current reading in this language every Started Book is a tier-3 candidate")
	assert.Equal(t, StudyTierUpcomingOther, order.Placements[studyID("beta")].Tier)
}

func TestOrderStudyStreamLeavesIdiomsOutOfTheOtherBookTier(t *testing.T) {
	idiom := IdiomItem("de", "ins gras beissen")
	signals := StudyReadingSignals{UpcomingOther: []StudyBookUpcoming{{
		BookID: "book-other",
		Counts: map[StudyItem]int{idiom: 5},
	}}}

	order := OrderStudyStream([]StudyCandidate{{StudyItem: idiom, Occurrences: 100}}, signals)

	assert.Equal(t, StudyPlacement{Tier: StudyTierFrequency}, order.Placements[idiom],
		"Idioms keep today's order whatever another Started Book's upcoming text holds")
}

// readSpan is one counting Read span over the given unit pieces.
func readSpan(duration int, pieces ...EncounterPiece) EncounterSpan {
	return EncounterSpan{Duration: duration, Pieces: pieces}
}

// sentence is one sentence of a unit at the given offsets.
func sentence(unit string, start, end, bookStart int64) StudyReadSentence {
	return StudyReadSentence{Unit: unit, Start: start, End: end, BookStart: bookStart}
}

func TestStudyReadTextOfIsTheSentencesCountingSpansCoverEntirely(t *testing.T) {
	readText := StudyReadTextOf([]StudyReadBook{{
		BookID: "book",
		Spans: []EncounterSpan{
			readSpan(30, EncounterPiece{Unit: "u1", Start: 0, End: 10}),
		},
		Sentences: []StudyReadSentence{
			sentence("u1", 0, 10, 0),
			sentence("u1", 11, 20, 0),
		},
	}})

	require.Len(t, readText, 1)
	assert.Equal(t, []StudyReadRange{{Start: 0, End: 10}}, readText[0].Ranges,
		"a sentence the span wholly covers is Read text, one it only partly covers is not")
}

func TestStudyBookReadTextCoversOnlyRangesInsideItsReadText(t *testing.T) {
	readText := StudyBookReadText{BookID: "book", Ranges: []StudyReadRange{{Start: 0, End: 10}, {Start: 20, End: 30}}}

	assert.True(t, readText.Covers(0, 10), "a whole Read range")
	assert.True(t, readText.Covers(22, 25), "a range inside a Read range")
	assert.False(t, readText.Covers(5, 22), "a range spanning unread text between Read ranges")
	assert.False(t, readText.Covers(10, 20), "unread text")
	assert.False(t, StudyBookReadText{BookID: "book"}.Covers(0, 1), "a Book with no Read text covers nothing")
	assert.True(t, StudyBookReadText{Ranges: []StudyReadRange{{Start: 0, End: StudyReadToEnd}}}.Covers(500, 600),
		"a whole-Book range covers any range")
}

func TestStudyReadTextOfTakesCoverageAcrossSpansTogether(t *testing.T) {
	readText := StudyReadTextOf([]StudyReadBook{{
		BookID: "book",
		Spans: []EncounterSpan{
			readSpan(30, EncounterPiece{Unit: "u1", Start: 0, End: 5}),
			readSpan(30, EncounterPiece{Unit: "u1", Start: 5, End: 10}),
		},
		Sentences: []StudyReadSentence{
			sentence("u1", 0, 10, 0),
			sentence("u1", 11, 20, 0),
		},
	}})

	assert.Equal(t, []StudyReadRange{{Start: 0, End: 10}}, readText[0].Ranges,
		"a sentence split across two spans is Read text once both parts are read")
}

func TestStudyReadTextOfKeepsNonContiguousReading(t *testing.T) {
	readText := StudyReadTextOf([]StudyReadBook{{
		BookID: "book",
		Spans: []EncounterSpan{
			readSpan(30, EncounterPiece{Unit: "u2", Start: 0, End: 10}),
			readSpan(30, EncounterPiece{Unit: "u3", Start: 0, End: 10}),
			readSpan(30, EncounterPiece{Unit: "u7", Start: 0, End: 10}),
		},
		Sentences: []StudyReadSentence{
			sentence("u1", 0, 10, 0),
			sentence("u2", 0, 10, 100),
			sentence("u3", 0, 10, 200),
			sentence("u4", 0, 10, 300),
			sentence("u7", 0, 10, 600),
		},
	}})

	assert.Equal(t, []StudyReadRange{
		{Start: 100, End: 110},
		{Start: 200, End: 210},
		{Start: 600, End: 610},
	}, readText[0].Ranges, "only the sentences of chapters 2, 3 and 7 are Read text")
}

func TestStudyReadTextOfIgnoresAnEmptyOrReversedPiece(t *testing.T) {
	readText := StudyReadTextOf([]StudyReadBook{{
		BookID: "book",
		Spans: []EncounterSpan{
			readSpan(30, EncounterPiece{Unit: "u1", Start: 10, End: 10}),
			readSpan(30, EncounterPiece{Unit: "u1", Start: 20, End: 10}),
		},
		Sentences: []StudyReadSentence{sentence("u1", 0, 10, 0)},
	}})

	assert.Empty(t, readText[0].Ranges, "an empty or reversed piece covers no sentence")
}

func TestStudyReadTextOfIgnoresTooBriefAndUnplacedSpans(t *testing.T) {
	readText := StudyReadTextOf([]StudyReadBook{{
		BookID: "book",
		Spans: []EncounterSpan{
			readSpan(int(MinEncounterSpanDuration/time.Second)-1, EncounterPiece{Unit: "u1", Start: 0, End: 10}),
			readSpan(30),
		},
		Sentences: []StudyReadSentence{sentence("u1", 0, 10, 0)},
	}})

	assert.Empty(t, readText[0].Ranges, "a too-brief span and an unplaced one give no Read text")
}

func TestStudyReadTextOfDoesNotShrinkWhenTheLearnerGoesBack(t *testing.T) {
	readText := StudyReadTextOf([]StudyReadBook{{
		BookID: "book",
		Spans: []EncounterSpan{
			readSpan(30, EncounterPiece{Unit: "u3", Start: 0, End: 10}),
			readSpan(30, EncounterPiece{Unit: "u1", Start: 0, End: 10}),
		},
		Sentences: []StudyReadSentence{
			sentence("u1", 0, 10, 0),
			sentence("u2", 0, 10, 100),
			sentence("u3", 0, 10, 200),
		},
	}})

	assert.Equal(t, []StudyReadRange{{Start: 0, End: 10}, {Start: 200, End: 210}}, readText[0].Ranges,
		"span order does not matter, and going back does not make a later read sentence unread")
}

func TestStudyReadTextOfTakesNoWholeBookShortcutWithoutASentenceCount(t *testing.T) {
	readText := StudyReadTextOf([]StudyReadBook{{
		BookID:    "book",
		Spans:     []EncounterSpan{readSpan(30, EncounterPiece{Unit: "u1", Start: 0, End: 10})},
		Sentences: []StudyReadSentence{sentence("u1", 0, 10, 0)},
	}})

	assert.Equal(t, []StudyReadRange{{Start: 0, End: 10}}, readText[0].Ranges,
		"an unknown sentence count never marks the whole Book read")
}

func TestStudyReadTextOfGivesABookWithNoSpansNoReadText(t *testing.T) {
	readText := StudyReadTextOf([]StudyReadBook{{
		BookID:    "book",
		Sentences: []StudyReadSentence{sentence("u1", 0, 10, 0)},
	}})

	require.Len(t, readText, 1)
	assert.Empty(t, readText[0].Ranges, "a Book with no counting spans has no Read text")
}

func TestStudyReadTextOfDecidesEveryBookItIsGiven(t *testing.T) {
	readText := StudyReadTextOf([]StudyReadBook{
		{
			BookID:        "read",
			Spans:         []EncounterSpan{readSpan(30, EncounterPiece{Unit: "u1", Start: 0, End: 10})},
			Sentences:     []StudyReadSentence{sentence("u1", 0, 10, 0)},
			SentenceCount: 1,
		},
		{BookID: "unread"},
	})

	require.Len(t, readText, 2)
	assert.Equal(t, []StudyReadRange{{Start: 0, End: StudyReadToEnd}}, readText[0].Ranges,
		"a Book whose every sentence is Read text covers the whole Book")
	assert.Empty(t, readText[1].Ranges, "a Book with no input has no Read text")
}

func TestInStudyReadTextIsHalfOpenAndBookAbsolute(t *testing.T) {
	readText := []StudyBookReadText{
		{BookID: "started", Ranges: []StudyReadRange{{Start: 0, End: 100}}},
		{BookID: "unstarted"},
	}
	tests := []struct {
		name   string
		bookID string
		offset int64
		want   bool
	}{
		{name: "the first read token is read", bookID: "started", offset: 0, want: true},
		{name: "the last token before the end is read", bookID: "started", offset: 99, want: true},
		{name: "the end offset is not read", bookID: "started", offset: 100, want: false},
		{name: "later text is not read", bookID: "started", offset: 101, want: false},
		{name: "a Book with no ranges has no Read text", bookID: "unstarted", offset: 0, want: false},
		{name: "a Book absent from the Read text has no Read text", bookID: "missing", offset: 0, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.want, InStudyReadText(readText, test.bookID, test.offset))
		})
	}
}

func TestInStudyReadTextCoversAWholeBook(t *testing.T) {
	readText := []StudyBookReadText{
		{BookID: "read", Ranges: []StudyReadRange{{Start: 0, End: StudyReadToEnd}}},
		{BookID: "part", Ranges: []StudyReadRange{{Start: 0, End: 100}}},
	}
	t.Run("a whole Book is all Read text", func(t *testing.T) {
		require.True(t, InStudyReadText(readText, "read", 0))
		require.True(t, InStudyReadText(readText, "read", 1_000_000))
	})
	t.Run("a whole Book restricts nothing", func(t *testing.T) {
		require.False(t, StudyReadTextRestrictsBook(readText, "read"))
	})
	t.Run("a Book absent from the Read text restricts it", func(t *testing.T) {
		require.True(t, StudyReadTextRestrictsBook(readText, "missing"))
	})
	t.Run("a partial Book restricts what lies outside it", func(t *testing.T) {
		require.True(t, StudyReadTextRestrictsBook(readText, "part"))
	})
}

func TestStudyReadingEvidenceFingerprintTracksReadTextAndAnalyses(t *testing.T) {
	readText := []StudyBookReadText{
		{BookID: "book-a", Ranges: []StudyReadRange{{Start: 0, End: 100}}},
		{BookID: "book-b"},
	}
	analyses := []StudyAnalysisRef{
		{BookID: "book-a", AnalysisRunID: "run-a1", CorpusID: "corpus-a1"},
		{BookID: "book-b", AnalysisRunID: "run-b1", CorpusID: "corpus-b1"},
	}
	base := StudyReadingEvidenceFingerprint(readText, analyses)

	t.Run("order does not matter", func(t *testing.T) {
		require.Equal(t, base, StudyReadingEvidenceFingerprint(
			[]StudyBookReadText{readText[1], readText[0]},
			[]StudyAnalysisRef{analyses[1], analyses[0]}))
	})
	t.Run("a moved Reading position changes it", func(t *testing.T) {
		require.NotEqual(t, base, StudyReadingEvidenceFingerprint(
			[]StudyBookReadText{{BookID: "book-a", Ranges: []StudyReadRange{{Start: 0, End: 101}}}, readText[1]}, analyses))
	})
	t.Run("a Book's new current analysis changes it", func(t *testing.T) {
		require.NotEqual(t, base, StudyReadingEvidenceFingerprint(readText, []StudyAnalysisRef{
			{BookID: "book-a", AnalysisRunID: "run-a2", CorpusID: "corpus-a2"}, analyses[1],
		}))
	})
	t.Run("a Book dropping out of Reading changes it", func(t *testing.T) {
		require.NotEqual(t, base, StudyReadingEvidenceFingerprint(readText, analyses[:1]))
	})
	t.Run("a new range changes it", func(t *testing.T) {
		require.NotEqual(t, base, StudyReadingEvidenceFingerprint(
			[]StudyBookReadText{{BookID: "book-a", Ranges: []StudyReadRange{{Start: 0, End: 50}, {Start: 60, End: 100}}}, readText[1]},
			analyses))
	})
	t.Run("no reading state is still an evidence value", func(t *testing.T) {
		require.NotEmpty(t, StudyReadingEvidenceFingerprint(nil, nil))
	})
}

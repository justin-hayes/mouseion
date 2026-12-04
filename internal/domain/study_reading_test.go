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

	order := OrderStudyStream(candidates, nil, signals)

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

	order := OrderStudyStream(candidates, nil, signals)

	assert.Equal(t, StudyPlacement{Tier: StudyTierUpcomingCurrent, UpcomingCount: UpcomingMinCount, BookID: "book-current"}, order.Placements[studyID("beta")])
	assert.Equal(t, StudyPlacement{Tier: StudyTierFrequency}, order.Placements[studyID("alpha")])
	assert.Equal(t, StudyPlacement{Tier: StudyTierFrequency}, order.Placements[studyID("gamma")],
		"one upcoming occurrence is below the threshold")
}

func TestOrderStudyStreamKeepsBoostsFirstAndGivesThemNoReadingTier(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 1},
		{StudyItem: studyID("beta"), Occurrences: 1},
	}
	signals := upcomingSignals(map[string]int{"alpha": 5, "beta": 4})

	order := OrderStudyStream(candidates, [][]StudyItem{ids("alpha")}, signals)

	assert.Equal(t, []string{"alpha", "beta"}, orderedLemmas(order.Candidates))
	assert.Equal(t, StudyPlacement{Tier: StudyTierBoost}, order.Placements[studyID("alpha")],
		"a Boost item keeps its place and shows no reading reason")
}

func TestOrderStudyStreamLeavesIdiomsOutOfTheReadingTiers(t *testing.T) {
	idiom := IdiomItem("de", "ins gras beissen")
	signals := StudyReadingSignals{CurrentBookID: "book-current", UpcomingCurrent: map[StudyItem]int{idiom: 5}}

	order := OrderStudyStream([]StudyCandidate{{StudyItem: idiom, Occurrences: 100}}, nil, signals)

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

	order := OrderStudyStream(candidates, nil, signals)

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

	order := OrderStudyStream(candidates, nil, signals)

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

	order := OrderStudyStream(candidates, nil, signals)

	assert.Equal(t, []string{"beta", "gamma", "alpha", "delta"}, orderedLemmas(order.Candidates),
		"tier 4 ranks by Lookup count, then the tier's words come before every frequency-order word")
}

func TestOrderStudyStreamKeepsEarlierReadingTiersOverLookups(t *testing.T) {
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 1},
		{StudyItem: studyID("beta"), Occurrences: 1},
	}
	signals := StudyReadingSignals{
		CurrentBookID:   "book-current",
		UpcomingCurrent: map[StudyItem]int{studyID("alpha"): UpcomingMinCount},
		LookupCounts:    map[StudyItem]int{studyID("alpha"): 5, studyID("beta"): 2},
	}

	order := OrderStudyStream(candidates, nil, signals)

	assert.Equal(t, []string{"alpha", "beta"}, orderedLemmas(order.Candidates))
	assert.Equal(t, StudyPlacement{Tier: StudyTierUpcomingCurrent, UpcomingCount: UpcomingMinCount, BookID: "book-current"}, order.Placements[studyID("alpha")],
		"a word upcoming in the Current reading stays in tier 2 however often it was looked up")
	assert.Equal(t, StudyPlacement{Tier: StudyTierLookedUp, LookupCount: 2}, order.Placements[studyID("beta")])
}

func TestOrderStudyStreamLeavesIdiomsOutOfTheLookupTier(t *testing.T) {
	idiom := IdiomItem("de", "ins gras beissen")
	signals := StudyReadingSignals{LookupCounts: map[StudyItem]int{idiom: 5}}

	order := OrderStudyStream([]StudyCandidate{{StudyItem: idiom, Occurrences: 100}}, nil, signals)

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

	order := OrderStudyStream(candidates, nil, signals)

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

	order := OrderStudyStream(candidates, nil, signals)

	assert.Equal(t, []string{"beta", "alpha"}, orderedLemmas(order.Candidates),
		"beta's three in one Book beat alpha's two plus two across two Books")
	assert.Equal(t, "book-two", order.Placements[studyID("beta")].BookID)
}

func TestOrderStudyStreamBreaksAnOtherBookTieByTheLaterLastRead(t *testing.T) {
	earlier := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	later := earlier.Add(48 * time.Hour)
	candidates := []StudyCandidate{
		{StudyItem: studyID("alpha"), Occurrences: 100},
		{StudyItem: studyID("beta"), Occurrences: 100},
	}
	signals := StudyReadingSignals{UpcomingOther: []StudyBookUpcoming{
		otherSignals("book-earlier", &earlier, map[string]int{"alpha": 3}),
		otherSignals("book-later", &later, map[string]int{"beta": 3}),
	}}

	order := OrderStudyStream(candidates, nil, signals)

	assert.Equal(t, []string{"beta", "alpha"}, orderedLemmas(order.Candidates),
		"equal counts go to the Book read more recently")
	assert.Equal(t, StudyPlacement{Tier: StudyTierUpcomingOther, UpcomingCount: 3, BookID: "book-later", BookLastRead: &later},
		order.Placements[studyID("beta")], "the card names the Book that won the tie")
}

func TestOrderStudyStreamKeepsATierTwoWordInTierTwo(t *testing.T) {
	candidates := []StudyCandidate{{StudyItem: studyID("alpha"), Occurrences: 1}}
	signals := upcomingSignals(map[string]int{"alpha": 2})
	signals.UpcomingOther = []StudyBookUpcoming{otherSignals("book-other", nil, map[string]int{"alpha": 9})}

	order := OrderStudyStream(candidates, nil, signals)

	assert.Equal(t, StudyPlacement{Tier: StudyTierUpcomingCurrent, UpcomingCount: 2, BookID: "book-current"},
		order.Placements[studyID("alpha")], "tier 2 wins over a larger count in another Book")
}

func TestOrderStudyStreamNeverUsesTheCurrentReadingAsAnotherBook(t *testing.T) {
	candidates := []StudyCandidate{{StudyItem: studyID("alpha"), Occurrences: 1}}
	signals := upcomingSignals(nil)
	signals.UpcomingOther = []StudyBookUpcoming{otherSignals("book-current", nil, map[string]int{"alpha": 5})}

	order := OrderStudyStream(candidates, nil, signals)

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

	order := OrderStudyStream(candidates, nil, signals)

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

	order := OrderStudyStream([]StudyCandidate{{StudyItem: idiom, Occurrences: 100}}, nil, signals)

	assert.Equal(t, StudyPlacement{Tier: StudyTierFrequency}, order.Placements[idiom],
		"Idioms keep today's order whatever another Started Book's upcoming text holds")
}

func TestUnreadStudyOffsetIsBookAbsoluteAndInclusive(t *testing.T) {
	unread := []StudyUnreadPart{
		{BookID: "started", StartBookOffset: 100},
		{BookID: "unstarted", StartBookOffset: 0},
	}

	assert.True(t, UnreadStudyOffset(unread, "started", 100), "the first unread token is unread")
	assert.True(t, UnreadStudyOffset(unread, "started", 101), "later text is unread")
	assert.False(t, UnreadStudyOffset(unread, "started", 99), "read text is allowed")
	assert.False(t, UnreadStudyOffset(unread, "to-read", 0), "a Book with no unread part is unrestricted")
}

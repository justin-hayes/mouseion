package domain

import (
	"testing"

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

func TestUpcomingHorizonAndThresholdAreNamedConstants(t *testing.T) {
	assert.Equal(t, 2, UpcomingMinCount)
	assert.Equal(t, 15000, UpcomingHorizon)
}

package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// screeningTable is a small frequency table written in the test, so the rule's
// inputs are stated here and never read from the real wordfreq data.
func screeningTable(values map[string]float64) StudyFrequencyTable {
	return StudyFrequencyTable(values)
}

// screeningCandidate is a word the learner has met in Read text, with no Study
// state to exclude it unless the test says otherwise.
func screeningCandidate(lemma, upos string, occurrences int64, forms ...string) StudyScreeningCandidate {
	return StudyScreeningCandidate{
		StudyItem:   WordItem("de", lemma, upos, ""),
		Occurrences: occurrences,
		Forms:       forms,
		InReadText:  true,
	}
}

func TestScreeningPageSizeIsForty(t *testing.T) {
	assert.Equal(t, 40, ScreeningPageSize)
}

func TestStudyFrequencyTotalSumsTheLemmaAndItsForms(t *testing.T) {
	table := screeningTable(map[string]float64{"haus": 3.0, "hauser": 2.0})
	total := StudyFrequencyTotal(WordItem("de", "haus", "NOUN", ""), []string{"Hauser"}, table)
	assert.InDelta(t, 1_000+100, total, 1e-9, "the lemma and its distinct forms are summed")
	assert.Zero(t, StudyFrequencyTotal(IdiomItem("de", "ins gras beissen"), nil, table), "an Idiom has no evidence")
	assert.Zero(t, StudyFrequencyTotal(WordItem("de", "haus", "NOUN", ""), nil, nil), "no table, no evidence")
}

func TestStudyScreeningEligibleNeedsAWordOfAnAnalyzablePartOfSpeech(t *testing.T) {
	table := screeningTable(map[string]float64{"haus": 5.0})
	status := StudyStatusAcquiring

	word := screeningCandidate("haus", "NOUN", 1)
	assert.True(t, StudyScreeningEligible(word, status, table), "a noun is a word")

	for _, upos := range []string{"NOUN", "VERB", "ADJ", "ADV"} {
		candidate := screeningCandidate("haus", upos, 1)
		assert.True(t, StudyScreeningEligible(candidate, status, table), upos)
	}
	for _, upos := range []string{"PRON", "DET", "ADP", "PART", ""} {
		candidate := screeningCandidate("haus", upos, 1)
		assert.False(t, StudyScreeningEligible(candidate, status, table), upos)
	}

	idiom := screeningCandidate("ins gras beissen", "", 1)
	idiom.ItemKind = StudyItemIdiom
	assert.False(t, StudyScreeningEligible(idiom, status, table), "Screening handles words only")
}

func TestStudyScreeningEligibleNeedsAnAcquiringLanguageWithFrequencyData(t *testing.T) {
	table := screeningTable(map[string]float64{"haus": 5.0})
	candidate := screeningCandidate("haus", "NOUN", 1)

	assert.True(t, StudyScreeningEligible(candidate, StudyStatusAcquiring, table))
	assert.False(t, StudyScreeningEligible(candidate, StudyStatusMaintaining, table), "Maintaining takes no new words")
	assert.False(t, StudyScreeningEligible(candidate, StudyStatusPaused, table), "Paused takes no new words")
	assert.False(t, StudyScreeningEligible(candidate, StudyStatusAcquiring, nil), "no frequency data, no order")
	assert.False(t, StudyScreeningEligible(candidate, StudyStatusAcquiring, StudyFrequencyTable{}), "an empty table has no data")
}

func TestStudyScreeningEligibleAppliesTheStudyFrequencyFloor(t *testing.T) {
	table := screeningTable(map[string]float64{
		"accorgere": 2.7,
		"accorgo":   2.7,
		"accorsi":   2.5,
		"haus":      StudyFrequencyFloor,
	})
	candidate := StudyScreeningCandidate{StudyItem: WordItem("it", "accorgere", "VERB", ""), Occurrences: 1, InReadText: true}
	assert.False(t, StudyScreeningEligible(candidate, StudyStatusAcquiring, table), "the lemma alone is below the floor")
	candidate.Forms = []string{"accorgo", "accorsi"}
	assert.True(t, StudyScreeningEligible(candidate, StudyStatusAcquiring, table), "the lemma and its forms cross the floor")

	atFloor := screeningCandidate("haus", "NOUN", 1)
	assert.True(t, StudyScreeningEligible(atFloor, StudyStatusAcquiring, table), "a value exactly at the floor is not below it")
}

func TestStudyScreeningEligibleNeedsNoStudyStateAndAReadTextOccurrence(t *testing.T) {
	table := screeningTable(map[string]float64{"haus": 5.0})
	status := StudyStatusAcquiring
	base := screeningCandidate("haus", "NOUN", 1)
	require.True(t, StudyScreeningEligible(base, status, table))

	inStudy := base
	inStudy.InStudy = true
	assert.False(t, StudyScreeningEligible(inStudy, status, table), "a word in study is never screened")

	// A withdrawn word still has Study progress, so it is InStudy and stays out.
	withdrawn := base
	withdrawn.InStudy = true
	assert.False(t, StudyScreeningEligible(withdrawn, status, table), "withdrawn progress is still progress")

	held := base
	held.Held = true
	assert.False(t, StudyScreeningEligible(held, status, table), "an open Wrong-word report holds the word")

	discarded := base
	discarded.Discarded = true
	assert.False(t, StudyScreeningEligible(discarded, status, table), "a Discarded word stays out")

	unread := base
	unread.InReadText = false
	assert.False(t, StudyScreeningEligible(unread, status, table), "a word never met in Read text is not screened")
}

func TestOrderStudyScreeningRanksByFrequencyThenOccurrencesThenKey(t *testing.T) {
	table := screeningTable(map[string]float64{
		"haus":    4.0,
		"hund":    4.0,
		"tisch":   3.5,
		"fenster": 3.1,
	})
	candidates := []StudyScreeningCandidate{
		screeningCandidate("fenster", "NOUN", 9),
		screeningCandidate("tisch", "NOUN", 1),
		screeningCandidate("hund", "NOUN", 3),
		screeningCandidate("haus", "VERB", 2),
		screeningCandidate("haus", "NOUN", 2),
	}

	ordered := OrderStudyScreening(candidates, table)
	require.Len(t, ordered, 5)
	assert.Equal(t, "hund", ordered[0].CanonicalLemma, "the highest summed frequency leads, ranked by occurrences")
	assert.Equal(t, "haus", ordered[1].CanonicalLemma, "an equal frequency and occurrence count falls to the key")
	assert.Equal(t, "NOUN", ordered[1].UPOS)
	assert.Equal(t, "haus", ordered[2].CanonicalLemma)
	assert.Equal(t, "VERB", ordered[2].UPOS)
	assert.Equal(t, "tisch", ordered[3].CanonicalLemma)
	assert.Equal(t, "fenster", ordered[4].CanonicalLemma, "occurrences never outrank a higher frequency")
}

func TestOrderStudyScreeningSumsEveryForm(t *testing.T) {
	table := screeningTable(map[string]float64{"accorgere": 2.7, "accorgo": 2.7, "accorsi": 2.5})
	low := screeningCandidate("accorgere", "VERB", 1)
	high := screeningCandidate("accorgere", "VERB", 1, "accorgo", "accorsi")
	high.Forms = []string{"accorgo", "accorsi"}

	ordered := OrderStudyScreening([]StudyScreeningCandidate{low, high}, table)
	require.Len(t, ordered, 2)
	assert.Equal(t, high.StudyItem, ordered[0].StudyItem, "the form sum, not the lemma alone, ranks a word")
}

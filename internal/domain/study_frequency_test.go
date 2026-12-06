package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// frequencyTable is a small table written in the test: the rule's inputs are
// stated here, never read from the real wordfreq data.
func frequencyTable(values map[string]float64) StudyFrequencyTable {
	return StudyFrequencyTable(values)
}

func TestStudyFrequencyBelowFloorSumsTheLemmaAndItsCorpusForms(t *testing.T) {
	table := frequencyTable(map[string]float64{
		"accorgere": 2.7, // the lemma alone is below the Zipf 3.0 floor
		"accorgo":   2.7,
		"accorsi":   2.5,
	})
	item := WordItem("it", "accorgere", "VERB", "")

	assert.True(t, StudyFrequencyBelowFloor(item, nil, table),
		"the lemma alone is below the floor")
	assert.False(t, StudyFrequencyBelowFloor(item, []string{"accorgo", "accorsi"}, table),
		"the lemma and its forms together cross the floor")
}

func TestStudyFrequencyBelowFloorPassesAValueExactlyAtTheFloor(t *testing.T) {
	table := frequencyTable(map[string]float64{"haus": StudyFrequencyFloor})
	assert.False(t, StudyFrequencyBelowFloor(WordItem("de", "haus", "NOUN", ""), nil, table),
		"a value exactly at the floor is not below it")
	assert.InDelta(t, 3.0, table["haus"], 1e-9, "the table holds a Zipf score")
}

func TestStudyFrequencyBelowFloorHasNoFloorWithoutATable(t *testing.T) {
	assert.False(t, StudyFrequencyBelowFloor(WordItem("la", "amo", "VERB", ""), nil, nil),
		"a language without frequency data has no floor")
	assert.False(t, StudyFrequencyBelowFloor(WordItem("de", "haus", "NOUN", ""), nil, StudyFrequencyTable{}),
		"an empty table has no data to decide with")
}

func TestStudyFrequencyBelowFloorLeavesIdiomsAlone(t *testing.T) {
	table := frequencyTable(map[string]float64{"haus": 5.0})
	assert.False(t, StudyFrequencyBelowFloor(IdiomItem("de", "ins gras beissen"), nil, table),
		"an Idiom has no floor")
}

func TestStudyFrequencyBelowFloorCutsAnIdentityTheLanguageDoesNotContain(t *testing.T) {
	table := frequencyTable(map[string]float64{"haus": 5.0})
	assert.True(t, StudyFrequencyBelowFloor(WordItem("it", "alzarmiare", "VERB", ""), nil, table),
		"a faux identity with no lemma and no Corpus forms is below the floor")
}

func TestStudyFrequencyBelowFloorFoldsFormsTheWayTheCorpusDoes(t *testing.T) {
	table := frequencyTable(map[string]float64{"λόγοσ": 3.0})
	assert.False(t, StudyFrequencyBelowFloor(WordItem("el", "λόγος", "NOUN", ""), nil, table),
		"the lemma is case-folded, Greek final sigma included")
	assert.False(t, StudyFrequencyBelowFloor(WordItem("el", "λόγος", "NOUN", ""), []string{"ΛΌΓΟΣ"}, table),
		"a Corpus form is folded the same way")
}

func TestStudyFrequencyTableForCoversTheLanguagesWithData(t *testing.T) {
	for _, language := range []string{"de", "it", "fr", "el"} {
		assert.NotNil(t, StudyFrequencyTableFor(language), language)
	}
	assert.Nil(t, StudyFrequencyTableFor("la"), "Latin has no table")
	assert.Nil(t, StudyFrequencyTableFor("grc"), "Ancient Greek has no table")
}

func TestStudyFrequencyTableForFindsACommonWord(t *testing.T) {
	assert.GreaterOrEqual(t, StudyFrequencyTableFor("de")["haus"], StudyFrequencyFloor,
		"the committed German table holds Haus")
}

func TestStudyFrequencyNoticeKeepsTheAttributionTheLicenceRequires(t *testing.T) {
	for _, want := range []string{
		"wordfreq",
		"Creative Commons Attribution-ShareAlike 4.0",
		"Google Books Ngrams",
		"OpenSubtitles",
		"SUBTLEX",
	} {
		assert.Contains(t, StudyFrequencyNotice, want,
			"the notice embedded with the tables keeps the credit wordfreq's terms require")
	}
}

func TestParseStudyFrequencyTablePanicsOnMalformedData(t *testing.T) {
	assert.Panics(t, func() { parseStudyFrequencyTable("de", "haus") },
		"a line without a tab cannot be read")
	assert.Panics(t, func() { parseStudyFrequencyTable("de", "haus\tnot-a-number") },
		"a score that is not a number cannot be read")
}

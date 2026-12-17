package domain

import (
	"math"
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

func TestStudyFrequencyBelowFloorCombinesAHyphenatedFormsParts(t *testing.T) {
	// The table holds the parts but not the hyphenated form, as the committed
	// tables do: wordfreq tokenizes on the hyphen, so grand-mère and U-Bahn are
	// absent while grand, mère, u and bahn are present.
	french := frequencyTable(map[string]float64{"grand": 5.79, "mère": 5.45})
	grandMère := WordItem("fr", "grand-mère", "NOUN", "")
	assert.False(t, StudyFrequencyBelowFloor(grandMère, nil, french),
		"the parts' combined frequency clears the floor")
	assert.InDelta(t, 1/(1/math.Pow(10, 5.79)+1/math.Pow(10, 5.45)), StudyFrequencyTotal(grandMère, nil, french), 1e-9,
		"the parts combine by wordfreq's multi-token rule, 1/f = Σ 1/fᵢ")

	german := frequencyTable(map[string]float64{"u": 5.51, "bahn": 5.04})
	assert.False(t, StudyFrequencyBelowFloor(WordItem("de", "U-Bahn", "NOUN", ""), nil, german),
		"the rule is generic: a German hyphenated word gets the same treatment")
}

func TestStudyFrequencyBelowFloorNeedsEveryPartOfAHyphenatedForm(t *testing.T) {
	// wordfreq's rule is 1/f = Σ 1/fᵢ, so an unknown part's term is infinite:
	// the combined form has no frequency at all and scores like an absent word.
	// The test states the rule in two languages; the real tables are never read.
	german := frequencyTable(map[string]float64{"bahn": 5.04})
	unknownPart := WordItem("de", "x-bahn", "NOUN", "")
	assert.True(t, StudyFrequencyBelowFloor(unknownPart, nil, german),
		"an unknown part makes the whole hyphenated form unknown, so it is below the floor")
	assert.InDelta(t, 0.0, StudyFrequencyTotal(unknownPart, nil, german), 1e-9,
		"an unknown part contributes no frequency, not the known part's")

	french := frequencyTable(map[string]float64{"mère": 5.45})
	assert.True(t, StudyFrequencyBelowFloor(WordItem("fr", "x-mère", "NOUN", ""), nil, french),
		"the same rule applies to a French hyphenated form")

	assert.True(t, StudyFrequencyBelowFloor(WordItem("de", "zirbel-farn", "NOUN", ""), nil, german),
		"a hyphenated form no part of which is known is below the floor")
	assert.True(t, StudyFrequencyBelowFloor(WordItem("de", "-bahn", "NOUN", ""), nil, german),
		"a hyphen with only one part is not a compound, so nothing is combined")
	assert.True(t, StudyFrequencyBelowFloor(WordItem("de", "zirbelfarn", "NOUN", ""), nil,
		frequencyTable(map[string]float64{"zirbel": 5.0, "farn": 5.0})),
		"without a hyphen the parts are not combined")
}

func TestStudyFrequencyBelowFloorUsesAHyphenatedFormTheTableHolds(t *testing.T) {
	table := frequencyTable(map[string]float64{"grand-mère": 5.0, "grand": 2.0, "mère": 2.0})
	assert.InDelta(t, math.Pow(10, 5.0), StudyFrequencyTotal(WordItem("fr", "grand-mère", "NOUN", ""), nil, table), 1e-9,
		"a form the table holds is used as it is, not combined from its parts")
}

func TestStudyFrequencyTotalSumsTheLemmaAndItsForms(t *testing.T) {
	table := frequencyTable(map[string]float64{"haus": 3.0, "hauser": 2.0})
	total := StudyFrequencyTotal(WordItem("de", "haus", "NOUN", ""), []string{"Hauser"}, table)
	assert.InDelta(t, 1_000+100, total, 1e-9, "the lemma and its distinct forms are summed")
	assert.Zero(t, StudyFrequencyTotal(IdiomItem("de", "ins gras beissen"), nil, table), "an Idiom has no evidence")
	assert.Zero(t, StudyFrequencyTotal(WordItem("de", "haus", "NOUN", ""), nil, nil), "no table, no evidence")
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

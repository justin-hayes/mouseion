package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// An Idiom introduced on a Study day is one of that day's new items, so it
// counts against the same daily allowance as a word (ADR 0137 §1).
func TestStudyNewWordCountCountsAnIdiomIntroduction(t *testing.T) {
	t.Parallel()
	now := berlin(11, 26, 9, 0)
	word := untouched("buch", berlin(11, 26, 5, 0))
	idiom := untouched("mit dem haus", berlin(11, 26, 5, 0))
	idiom.StudyItem = IdiomItem("de", "mit dem haus")
	carried := untouched("alt", berlin(11, 25, 9, 0))

	assert.Equal(t, 1, StudyNewWordCount([]StudyProgress{word}, now))
	assert.Equal(t, 2, StudyNewWordCount([]StudyProgress{word, idiom}, now), "the Idiom counts beside a word")
	assert.Equal(t, 1, StudyNewWordCount([]StudyProgress{carried, idiom}, now), "only the day's introductions count, whatever their kind")
}

// A pending Idiom is still being prepared, so it counts as one item, and it is
// no candidate while the switch is off (ADR 0137 §1).
func TestCountStudyNewWordsCountsAPendingIdiom(t *testing.T) {
	t.Parallel()
	idiom := StudyMaterial{StudyItem: IdiomItem("de", "mit dem haus"), State: StudyMaterialPending}

	all, idioms := CountStudyNewWords(StudyNewWordCandidates([]StudyMaterial{idiom}, nil, nil, true))
	assert.Equal(t, StudyMaterialCounts{Preparing: 1}, all)
	assert.Equal(t, StudyMaterialCounts{Preparing: 1}, idioms)

	all, idioms = CountStudyNewWords(StudyNewWordCandidates([]StudyMaterial{idiom}, nil, nil, false))
	assert.Zero(t, all)
	assert.Zero(t, idioms)
}

// A report or discard names one Study item, so an Idiom and a word spelled like
// it stay apart when Today and preparation choose what to offer (ADR 0137 §1).
func TestStudyUnofferedIdentitiesKeepAnIdiomApartFromAWordSpelledLikeIt(t *testing.T) {
	t.Parallel()
	idiom := IdiomItem("de", "haus")
	word := WordItem("de", "haus", "NOUN", "")
	assert.NotEqual(t, word, idiom, "the kind is part of the identity")

	t.Run("a discarded Idiom leaves the word spelled like it alone", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []StudyItem{idiom}, StudyUnofferedIdentities(nil, []StudyDiscard{{StudyItem: idiom}}))
	})
	t.Run("an open Wrong-word report on the word leaves the Idiom alone", func(t *testing.T) {
		t.Parallel()
		reports := []StudyReport{{StudyItem: word, Kind: StudyReportWrongWord}}
		assert.Equal(t, []StudyItem{word}, StudyHeldIdentities(reports))
		assert.Equal(t, []StudyItem{word}, StudyUnofferedIdentities(reports, nil))
	})
}

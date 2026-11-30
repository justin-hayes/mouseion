package domain

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func boostWord(lemma string, occurrences int64) BoostCandidate {
	return BoostCandidate{StudyItem: WordItem("de", lemma, "NOUN", ""), Occurrences: occurrences}
}

func TestSelectBoostItemsRanksByOccurrencesThenTheStreamTieBreak(t *testing.T) {
	idiom := BoostCandidate{StudyItem: IdiomItem("de", "auf jeden fall"), Occurrences: 5}
	items := SelectBoostItems([]BoostCandidate{boostWord("zug", 5), idiom, boostWord("baum", 5), boostWord("haus", 9)}, nil)
	assert.Equal(t, []StudyItem{
		WordItem("de", "haus", "NOUN", ""), WordItem("de", "baum", "NOUN", ""), WordItem("de", "zug", "NOUN", ""), idiom.StudyItem,
	}, items, "more occurrences first; ties by kind (words before Idioms) and key")
}

func TestSelectBoostItemsSkipsUnavailableItems(t *testing.T) {
	skipped := WordItem("de", "haus", "NOUN", "")
	items := SelectBoostItems([]BoostCandidate{boostWord("haus", 9), boostWord("baum", 1)}, map[StudyItem]bool{skipped: true})
	assert.Equal(t, []StudyItem{WordItem("de", "baum", "NOUN", "")}, items)
}

func TestSelectBoostItemsSkipsDiscardedItemsAndListsTheNextMostFrequent(t *testing.T) {
	discarded := WordItem("de", "haus", "NOUN", "")
	items := SelectBoostItems([]BoostCandidate{boostWord("haus", 9), boostWord("baum", 3), boostWord("zug", 1)}, map[StudyItem]bool{discarded: true})
	assert.Equal(t, []StudyItem{WordItem("de", "baum", "NOUN", ""), WordItem("de", "zug", "NOUN", "")}, items)
}

func TestSelectBoostItemsStopsAtTheBoostSize(t *testing.T) {
	var candidates []BoostCandidate
	for i := range BoostSize + 7 {
		candidates = append(candidates, boostWord(fmt.Sprintf("w%03d", i), int64(1000-i)))
	}
	items := SelectBoostItems(candidates, nil)
	assert.Len(t, items, BoostSize)
	assert.Equal(t, "w000", items[0].CanonicalLemma)
	assert.Equal(t, fmt.Sprintf("w%03d", BoostSize-1), items[BoostSize-1].CanonicalLemma)
}

func TestSelectBoostItemsOfNothingIsEmptyAndLeavesTheInputAlone(t *testing.T) {
	assert.Empty(t, SelectBoostItems(nil, nil))
	input := []BoostCandidate{boostWord("b", 1), boostWord("a", 2)}
	SelectBoostItems(input, nil)
	assert.Equal(t, "b", input[0].CanonicalLemma)
}

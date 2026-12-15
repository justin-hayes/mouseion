package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func spreadReview(lemma string) StudyDayPlanItem {
	return StudyDayPlanItem{Kind: StudyDayPlanReview, Item: WordItem("de", lemma, "NOUN", "")}
}

func spreadEntry(kind StudyDayPlanItemKind, lemma string) StudyDayPlanItem {
	return StudyDayPlanItem{Kind: kind, Item: WordItem("de", lemma, "NOUN", "")}
}

func spreadOrderAndPositions(items []StudyDayPlanItem) ([]string, []int64) {
	lemmas := make([]string, len(items))
	positions := make([]int64, len(items))
	for i, item := range items {
		lemmas[i] = item.Item.CanonicalLemma
		positions[i] = item.Position
	}
	return lemmas, positions
}

func TestSpreadStudyDayPlanItemsPlacesNonReviewsEvenlyAmongReviews(t *testing.T) {
	t.Parallel()
	reviews := []StudyDayPlanItem{spreadReview("r1"), spreadReview("r2"), spreadReview("r3"), spreadReview("r4"), spreadReview("r5"), spreadReview("r6")}
	newWords := []StudyDayPlanItem{spreadEntry(StudyDayPlanNewWord, "n1"), spreadEntry(StudyDayPlanNewWord, "n2")}

	items := SpreadStudyDayPlanItems(reviews, newWords, nil, nil)
	lemmas, positions := spreadOrderAndPositions(items)
	// ceil(1*6/3)=2 and ceil(2*6/3)=4: one entry after every second review.
	assert.Equal(t, []string{"r1", "r2", "n1", "r3", "r4", "n2", "r5", "r6"}, lemmas)
	for i, position := range positions {
		assert.Equal(t, int64(i)<<32, position, "output index i takes sparse position i<<32")
	}
}

func TestSpreadStudyDayPlanItemsKeepsCombinedTieOrderAndPerKindOrder(t *testing.T) {
	t.Parallel()
	reviews := []StudyDayPlanItem{spreadReview("r1"), spreadReview("r2"), spreadReview("r3")}
	newWords := []StudyDayPlanItem{spreadEntry(StudyDayPlanNewWord, "n1"), spreadEntry(StudyDayPlanNewWord, "n2")}
	productionReviews := []StudyDayPlanItem{spreadEntry(StudyDayPlanProductionReview, "p1")}
	firstProductions := []StudyDayPlanItem{spreadEntry(StudyDayPlanFirstProduction, "f1")}

	items := SpreadStudyDayPlanItems(reviews, newWords, productionReviews, firstProductions)
	lemmas, _ := spreadOrderAndPositions(items)
	// Combined order is round-robin by tie order: n1, p1, f1, n2.
	// ceil(j*3/5) gives 1, 2, 2, 3.
	assert.Equal(t, []string{"r1", "n1", "r2", "p1", "f1", "r3", "n2"}, lemmas)
}

func TestSpreadStudyDayPlanItemsHandlesReviewsOnlyAndEntriesOnly(t *testing.T) {
	t.Parallel()
	reviews := []StudyDayPlanItem{spreadReview("r1"), spreadReview("r2")}
	entries := []StudyDayPlanItem{spreadEntry(StudyDayPlanNewWord, "n1"), spreadEntry(StudyDayPlanNewWord, "n2")}

	reviewOnly := SpreadStudyDayPlanItems(reviews, nil, nil, nil)
	lemmas, positions := spreadOrderAndPositions(reviewOnly)
	assert.Equal(t, []string{"r1", "r2"}, lemmas)
	assert.Equal(t, []int64{0, 1 << 32}, positions)

	entryOnly := SpreadStudyDayPlanItems(nil, entries, nil, nil)
	lemmas, positions = spreadOrderAndPositions(entryOnly)
	assert.Equal(t, []string{"n1", "n2"}, lemmas)
	assert.Equal(t, []int64{0, 1 << 32}, positions)

	empty := SpreadStudyDayPlanItems(nil, nil, nil, nil)
	require.Empty(t, empty)
}

func TestPlanStudyDayNewWordsTakesEligibleDistinctCandidatesUpToTheLimit(t *testing.T) {
	t.Parallel()
	word := func(lemma string) StudyItem { return WordItem("de", lemma, "NOUN", "") }
	idiom := IdiomItem("de", "mit dem haus")
	ordered := []StudyCandidate{
		{StudyItem: word("a")}, {StudyItem: word("a")}, {StudyItem: word("b")}, {StudyItem: idiom}, {StudyItem: word("c")},
	}
	eligible := map[StudyItem]bool{word("a"): true, word("b"): false, idiom: true, word("c"): true}

	items := PlanStudyDayNewWords(ordered, eligible, 5)
	lemmas := make([]string, len(items))
	for i, item := range items {
		assert.Equal(t, StudyDayPlanNewWord, item.Kind)
		lemmas[i] = item.Item.CanonicalLemma
	}
	assert.Equal(t, []string{"a", "mit dem haus", "c"}, lemmas, "order is kept, duplicates and ineligible candidates are skipped, each counts once")

	limited := PlanStudyDayNewWords(ordered, eligible, 2)
	assert.Len(t, limited, 2, "the setting caps the entries")
	assert.Nil(t, PlanStudyDayNewWords(ordered, eligible, 0), "zero takes none")
}

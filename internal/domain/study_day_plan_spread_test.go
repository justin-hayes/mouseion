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

func TestRespreadStudyDayPlanItemsFreezesAnchorsAndPlacesTheUnseenTail(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	shown := spreadEntry(StudyDayPlanNewWord, "shown")
	shown.Position = 3 << 32
	shown.ShownAt = now
	removed := spreadEntry(StudyDayPlanNewWord, "gone")
	removed.Position = 2<<32 + 1
	removed.RemovedAt = now
	removed.RemovedReason = StudyDayPlanRemovedDiscarded
	first := spreadEntry(StudyDayPlanNewWord, "n1")
	first.Position = 1 << 32
	second := spreadEntry(StudyDayPlanNewWord, "n2")
	second.Position = 9 << 32
	review1 := spreadReview("r1")
	review1.Position = 0
	review2 := spreadReview("r2")
	review2.Position = 4 << 32

	items, err := RespreadStudyDayPlanItems([]StudyDayPlanItem{review2, second, removed, shown, first, review1})
	require.NoError(t, err)
	lemmas, positions := spreadOrderAndPositions(items)
	assert.Equal(t, []string{"r1", "gone", "shown", "n1", "r2", "n2"}, lemmas,
		"anchors and frozen entries keep their places; unseen entries are spread among the reviews and a tail is appended")
	assert.Equal(t, int64(0), positions[0])
	assert.Equal(t, removed.Position, positions[1])
	assert.Equal(t, shown.Position, positions[2])
	assert.Equal(t, int64(4)<<32, positions[4])
	assert.Positive(t, positions[3])
	assert.Greater(t, positions[3], shown.Position)
	assert.Less(t, positions[3], int64(4)<<32)
	assert.Greater(t, positions[5], int64(4)<<32, "an entry after the last anchor is appended beyond it")
	assert.NotEqual(t, removed.Position, positions[5], "an occupied history position is never reused")
}

func TestRespreadStudyDayPlanItemsFallsBackPastDenseAnchorsWithoutRenumberingThem(t *testing.T) {
	t.Parallel()
	r1, r2, r3 := spreadReview("r1"), spreadReview("r2"), spreadReview("r3")
	r1.Position, r2.Position, r3.Position = 0, 1, 2
	entry := spreadEntry(StudyDayPlanNewWord, "n1")
	entry.Position = 3

	items, err := RespreadStudyDayPlanItems([]StudyDayPlanItem{r3, entry, r1, r2})
	require.NoError(t, err)
	lemmas, positions := spreadOrderAndPositions(items)
	assert.Equal(t, []string{"r1", "r2", "r3", "n1"}, lemmas, "a dense gap appends the entry after the anchors")
	assert.Equal(t, []int64{0, 1, 2}, []int64{positions[0], positions[1], positions[2]}, "anchors are never renumbered")
	assert.Greater(t, positions[3], int64(2))
}

func TestRespreadStudyDayPlanItemsRejectsInvalidPositions(t *testing.T) {
	t.Parallel()
	_, err := RespreadStudyDayPlanItems([]StudyDayPlanItem{
		{ID: "a", Position: 1, Kind: StudyDayPlanReview},
		{ID: "b", Position: 1, Kind: StudyDayPlanNewWord},
	})
	require.Error(t, err, "duplicate positions are refused")

	_, err = RespreadStudyDayPlanItems([]StudyDayPlanItem{{ID: "a", Position: -1, Kind: StudyDayPlanReview}})
	require.Error(t, err, "a negative position is refused")
}

func TestRespreadStudyDayPlanItemsKeepsProductionOrderAndReturningEntries(t *testing.T) {
	t.Parallel()
	first := spreadEntry(StudyDayPlanFirstProduction, "f1")
	first.Position = 3 << 32
	prod := spreadEntry(StudyDayPlanProductionReview, "p1")
	prod.Position = 2 << 32
	word := spreadEntry(StudyDayPlanNewWord, "n1")
	word.Position = 1 << 32
	returns := 6
	again := spreadEntry(StudyDayPlanNewWord, "again")
	again.Position = 5 << 32
	again.ReturnsAfter = &returns
	review1, review2 := spreadReview("r1"), spreadReview("r2")
	review1.Position, review2.Position = 0, 4<<32

	items, err := RespreadStudyDayPlanItems([]StudyDayPlanItem{again, review2, first, prod, word, review1})
	require.NoError(t, err)
	lemmas, positions := spreadOrderAndPositions(items)
	assert.Equal(t, []string{"r1", "n1", "p1", "r2", "again", "f1"}, lemmas)
	assert.Equal(t, int64(0), positions[0])
	assert.Equal(t, int64(4)<<32, positions[3])
	assert.Equal(t, int64(5)<<32, positions[4], "an Again entry with a return threshold is frozen in place")
	require.NotNil(t, items[4].ReturnsAfter)
	assert.Equal(t, 6, *items[4].ReturnsAfter)
}

func TestRespreadStudyDayPlanItemsWithoutReviewsUsesSparseOrder(t *testing.T) {
	t.Parallel()
	word := spreadEntry(StudyDayPlanNewWord, "n1")
	word.Position = 9 << 32
	production := spreadEntry(StudyDayPlanProductionReview, "p1")
	production.Position = 2 << 32
	items, err := RespreadStudyDayPlanItems([]StudyDayPlanItem{production, word})
	require.NoError(t, err)
	lemmas, positions := spreadOrderAndPositions(items)
	assert.Equal(t, []string{"n1", "p1"}, lemmas, "round-robin tie order places new words before Production entries")
	assert.Equal(t, []int64{0, 1 << 32}, positions)
}

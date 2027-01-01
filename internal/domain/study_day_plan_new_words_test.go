package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyDayPlanNewWordsScenario helpers are in study_day_plan_test.go; this file
// holds the new-word selection and material rules.

func TestStudyDayPlanCanFillNewWords(t *testing.T) {
	t.Parallel()
	empty := StudyDayPlan{}
	assert.True(t, StudyDayPlanCanFillNewWords(empty, 10, 10, true), "ready words reach the setting")
	assert.True(t, StudyDayPlanCanFillNewWords(empty, 1, 10, false), "nothing is being prepared")
	assert.False(t, StudyDayPlanCanFillNewWords(empty, 1, 10, true), "ready words below the setting wait while material is prepared")
	assert.False(t, StudyDayPlanCanFillNewWords(empty, 0, 0, false), "a zero setting plans nothing")
	held := StudyDayPlan{Items: []StudyDayPlanItem{{Kind: StudyDayPlanReview, RemovedAt: berlin(11, 25, 9, 0), RemovedReason: StudyDayPlanRemovedHeld}}}
	assert.False(t, StudyDayPlanCanFillNewWords(held, 10, 10, false), "a plan that has held an entry is never filled again")
}

func TestStudyNewWordMaterialPreparing(t *testing.T) {
	t.Parallel()
	pending := StudyMaterial{State: StudyMaterialPending}
	waiting := StudyMaterial{State: StudyMaterialPending, ReadingEvidenceFingerprint: "evidence"}
	ready := StudyMaterial{State: StudyMaterialReady}
	assert.True(t, StudyNewWordMaterialPreparing([]StudyMaterial{pending}, "evidence"), "a pending material not waiting is being prepared")
	assert.False(t, StudyNewWordMaterialPreparing([]StudyMaterial{waiting}, "evidence"), "waiting on current reading evidence is not being prepared")
	assert.True(t, StudyNewWordMaterialPreparing([]StudyMaterial{waiting}, "new evidence"), "changed reading evidence retries it")
	assert.False(t, StudyNewWordMaterialPreparing([]StudyMaterial{ready}, "evidence"), "ready material is not being prepared")
	assert.False(t, StudyNewWordMaterialPreparing(nil, "evidence"))
}

func TestStudyNewWordMaterialUsableRequiresReadyMaterialInReadText(t *testing.T) {
	t.Parallel()
	book := StudyBookReadText{BookID: "book", Ranges: []StudyReadRange{{Start: 10, End: 20}}}
	readText := []StudyBookReadText{book}
	position := StudyMaterialPosition{BookID: "book", BookStartOffset: 15}
	material := StudyMaterial{State: StudyMaterialReady, BookID: "book"}

	assert.True(t, StudyNewWordMaterialUsable(material, position, readText))
	material.State = StudyMaterialPending
	assert.False(t, StudyNewWordMaterialUsable(material, position, readText), "pending material is not ready")
	material.State = StudyMaterialReady
	assert.False(t, StudyNewWordMaterialUsable(material, StudyMaterialPosition{BookID: "book", BookStartOffset: 5}, readText), "a sentence outside Read text is not usable")
	assert.False(t, StudyNewWordMaterialUsable(material, StudyMaterialPosition{}, readText), "an unlocatable Book-backed material fails closed")
	assert.False(t, StudyNewWordMaterialUsable(material, StudyMaterialPosition{BookID: "other"}, readText), "a position from another Book fails closed")
}

func TestStudyNewWordProgressBlocksOnlyNonNewWords(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	untouched := StudyProgress{StudyItem: WordItem("de", "neu", "NOUN", ""), Memory: StudyMemory{State: StudyStateNew}}
	assert.False(t, StudyNewWordProgressBlocks(untouched), "an untouched legacy batch row does not block the new-word stream")
	assert.False(t, StudyNewWordProgressExcluded(untouched, now))

	graded := untouched
	graded.Memory.Reps = 1
	assert.True(t, StudyNewWordProgressBlocks(graded), "a graded word is in study")

	held := untouched
	held.Held = true
	assert.True(t, StudyNewWordProgressBlocks(held))

	withdrawn := untouched
	withdrawn.Withdrawn = true
	assert.True(t, StudyNewWordProgressBlocks(withdrawn))

	reintroducing := untouched
	reintroducing.Reintroducing = true
	assert.True(t, StudyNewWordProgressBlocks(reintroducing))

	replaced := untouched
	replaced.ContextReportedAt = now.Add(-time.Hour)
	assert.True(t, StudyNewWordProgressExcluded(replaced, now), "a context replaced today is excluded")
	assert.False(t, StudyNewWordProgressExcluded(replaced, now.AddDate(0, 0, 1)), "a context replaced yesterday is offered again")
}

func TestStudyNewWordBlockedIdentities(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	word := func(lemma string) StudyItem { return WordItem("fr", lemma, "NOUN", "") }
	held, discarded, markedKnown := word("gehalten"), word("verworfen"), word("bekannt")
	withdrawn, reintroducing, inStudy := word("zurueckgezogen"), word("wieder"), word("gelernt")
	replaced, untouched, free := word("ersetzt"), word("neu"), word("frei")
	reports := []StudyReport{{StudyItem: held, Kind: StudyReportWrongWord}}
	discards := []StudyDiscard{
		{StudyItem: discarded, Disposition: StudyDiscardDiscarded},
		{StudyItem: markedKnown, Disposition: StudyDiscardMarkedKnown},
	}
	progress := []StudyProgress{
		{StudyItem: withdrawn, Memory: StudyMemory{State: StudyStateNew}, Withdrawn: true},
		{StudyItem: reintroducing, Memory: StudyMemory{State: StudyStateNew}, Reintroducing: true},
		{StudyItem: inStudy, Memory: StudyMemory{State: StudyStateReview, Reps: 1}},
		{StudyItem: replaced, Memory: StudyMemory{State: StudyStateNew}, ContextReportedAt: now.Add(-time.Hour)},
		{StudyItem: untouched, Memory: StudyMemory{State: StudyStateNew}},
	}
	blocked := StudyNewWordBlockedIdentities("de", reports, discards, progress, now)

	blockedCases := []struct {
		name string
		word StudyItem
		want bool
	}{
		{"a held word", held, true},
		{"a discarded word", discarded, true},
		{"a Marked known word", markedKnown, true},
		{"a withdrawn word", withdrawn, true},
		{"a re-introducing word", reintroducing, true},
		{"a context-replaced word", replaced, true},
		{"an in-study word", inStudy, true},
		{"an untouched new word with progress", untouched, false},
		{"a word with no block", free, false},
	}
	for _, tc := range blockedCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			identity := tc.word
			identity.Language = "de"
			require.Equal(t, tc.want, blocked[identity])
		})
	}
	t.Run("every blocked identity carries the plan's language", func(t *testing.T) {
		t.Parallel()
		for identity := range blocked {
			require.Equal(t, "de", identity.Language)
		}
	})
}

func TestPlanStudyDayReviewsAdmitsPriorDayLearningDueAtTheBoundary(t *testing.T) {
	t.Parallel()
	dayStart := berlin(11, 25, 5, 0)
	// Graded Again just before 05:00 on the day before; its repeat is capped at
	// the boundary and becomes a recognition review entry.
	again := planProgress("wieder", StudyStateLearning, berlin(11, 25, 5, 5), berlin(11, 25, 4, 55))
	// Graded Again after 05:00 today: it is today's learning, not a planned review.
	todayLearning := planProgress("heute", StudyStateLearning, berlin(11, 25, 9, 0), berlin(11, 25, 6, 0))
	// Without a review time, a learning card is not a planned day-boundary review.
	unknown := planProgress("ohne", StudyStateLearning, berlin(11, 25, 9, 0), time.Time{})

	items := PlanStudyDayReviews([]StudyProgress{again, todayLearning, unknown}, dayStart)
	require.Len(t, items, 1)
	assert.Equal(t, "wieder", items[0].Item.CanonicalLemma)
	assert.Equal(t, StudyDayPlanReview, items[0].Kind)
}

func TestNextStudyDayPlanItemServesNewWordsInPlanPositionOrder(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	due := berlin(11, 24, 9, 0)
	review := planProgress("review", StudyStateReview, due, berlin(11, 20, 9, 0))
	plan := StudyDayPlan{
		Language: "de",
		Items: []StudyDayPlanItem{
			{ID: "r1", Position: 0, Kind: StudyDayPlanReview, Item: WordItem("de", "review", "NOUN", "")},
			{ID: "n1", Position: 1 << 32, Kind: StudyDayPlanNewWord, Item: WordItem("de", "new", "NOUN", "")},
		},
	}

	item, ok := NextStudyDayPlanItem(plan, []StudyProgress{review}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanReview, item.Kind)
	assert.Equal(t, "review", item.Item.CanonicalLemma)

	// Completing the review leaves the new word, which has no progress row yet.
	plan.Items[0].CompletedAt = now
	item, ok = NextStudyDayPlanItem(plan, []StudyProgress{review}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanNewWord, item.Kind)
	assert.Equal(t, "new", item.Item.CanonicalLemma)
	assert.Equal(t, "de", item.Item.Language)

	// A superseded/withdrawn progress row for the new word is not served.
	withdrawn := StudyProgress{StudyItem: WordItem("de", "new", "NOUN", ""), Memory: StudyMemory{State: StudyStateNew}}
	withdrawn.Withdrawn = true
	_, ok = NextStudyDayPlanItem(plan, []StudyProgress{review, withdrawn}, now)
	assert.False(t, ok)

	// An untouched legacy row for it stays servable.
	legacy := StudyProgress{StudyItem: WordItem("de", "new", "NOUN", ""), Memory: StudyMemory{State: StudyStateNew}, IntroducedAt: berlin(11, 23, 9, 0)}
	item, ok = NextStudyDayPlanItem(plan, []StudyProgress{review, legacy}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanNewWord, item.Kind)
}

func TestStudyDayPlanRemainingNewWordsCountsActiveNewWordEntries(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	plan := StudyDayPlan{Items: []StudyDayPlanItem{
		{Kind: StudyDayPlanNewWord},
		{Kind: StudyDayPlanNewWord, CompletedAt: now},
		{Kind: StudyDayPlanNewWord, RemovedAt: now, RemovedReason: StudyDayPlanRemovedDiscarded},
		{Kind: StudyDayPlanReview},
	}}
	assert.Equal(t, 1, plan.RemainingNewWords())
	assert.True(t, StudyNewWordProgressBlocks(StudyProgress{}))
}

func TestNextStudyDayPlanItemServesANewWordsAgainRepeat(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	word := WordItem("de", "new", "NOUN", "")
	returns := 7
	plan := StudyDayPlan{
		Language: "de", AnswerCount: 1,
		Items: []StudyDayPlanItem{
			{ID: "n1", Position: 0, Kind: StudyDayPlanNewWord, Item: word, ReturnsAfter: &returns},
		},
	}
	learning := StudyProgress{
		StudyItem: word,
		Memory:    StudyMemory{State: StudyStateLearning, Reps: 1, Due: now.Add(-time.Minute)},
	}
	// The pending return is served once the plan's answer count reaches its
	// threshold; before then nothing else is left, so it is taken at once as
	// the earliest pending return.
	item, ok := NextStudyDayPlanItem(plan, []StudyProgress{learning}, now)
	require.True(t, ok, "an Again new-word entry stays servable as a pending return")
	assert.Equal(t, StudyDayPlanNewWord, item.Kind)
	assert.Equal(t, "new", item.Item.CanonicalLemma)

	// A graded new-word entry with no return left is not a fresh serving.
	plan.AnswerCount = 7
	item, ok = NextStudyDayPlanItem(plan, []StudyProgress{learning}, now)
	require.True(t, ok, "the reached threshold serves the return")
	assert.Equal(t, StudyDayPlanNewWord, item.Kind)
}

func TestStudyDayPlanNewWordStaleAndNextSwapCandidate(t *testing.T) {
	t.Parallel()
	word := func(lemma string) StudyItem { return WordItem("de", lemma, "NOUN", "") }
	staleItem := StudyDayPlanItem{ID: "n1", PlanID: "plan", Position: 1 << 32, Kind: StudyDayPlanNewWord, Item: word("a")}
	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{
		{ID: "r1", Position: 0, Kind: StudyDayPlanReview, Item: word("review")},
		staleItem,
	}}
	eligible := map[StudyItem]bool{word("a"): false, word("b"): true, word("c"): true}
	assert.True(t, StudyDayPlanNewWordStale(plan, staleItem, eligible), "an identity no longer eligible is stale")
	assert.False(t, StudyDayPlanNewWordStale(plan, staleItem, map[StudyItem]bool{word("a"): true}))

	duplicate := plan
	duplicate.Items = append(append([]StudyDayPlanItem(nil), plan.Items...), StudyDayPlanItem{ID: "n2", Position: 2 << 32, Kind: StudyDayPlanNewWord, Item: word("a")})
	assert.True(t, StudyDayPlanNewWordStale(duplicate, staleItem, map[StudyItem]bool{word("a"): true}), "a second active entry makes it stale")

	ordered := []StudyCandidate{{StudyItem: word("a")}, {StudyItem: word("b")}, {StudyItem: word("c")}}
	usedPlan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{
		staleItem,
		{ID: "done", Position: 2 << 32, Kind: StudyDayPlanNewWord, Item: word("b"), CompletedAt: berlin(11, 25, 9, 0)},
	}}
	candidate, ok := NextStudyDayPlanNewWordCandidate(usedPlan, staleItem, ordered, map[StudyItem]bool{word("a"): true, word("b"): true, word("c"): true})
	require.True(t, ok)
	assert.Equal(t, word("c"), candidate.Item, "used and completed identities are skipped")
	assert.Equal(t, staleItem.ID, candidate.ID, "the entry's row stays in place")
	assert.Equal(t, staleItem.Position, candidate.Position)
	assert.Equal(t, staleItem.PlanID, candidate.PlanID)
	assert.True(t, candidate.ShownAt.IsZero())
	assert.Equal(t, StudyDayPlanNewWord, candidate.Kind)

	none, ok := NextStudyDayPlanNewWordCandidate(usedPlan, staleItem, ordered[:2], map[StudyItem]bool{word("a"): true, word("b"): true})
	assert.False(t, ok, "no unused ready candidate leaves the entry as it was")
	assert.Equal(t, StudyDayPlanItem{}, none)
}

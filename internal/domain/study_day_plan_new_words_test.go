package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyDayPlanNewWordsScenario helpers are in study_day_plan_test.go; this file
// holds the new-word selection and material rules.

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

func TestTopUpStudyDayPlanNewWordsFillsToTheSettingInCandidateOrder(t *testing.T) {
	t.Parallel()
	word := func(lemma string) StudyItem { return WordItem("de", lemma, "NOUN", "") }
	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{
		{ID: "r1", Position: 0, Kind: StudyDayPlanReview, Item: word("review")},
		{ID: "n1", Position: 1 << 32, Kind: StudyDayPlanNewWord, Item: word("a")},
	}}
	ordered := []StudyCandidate{{StudyItem: word("a")}, {StudyItem: word("b")}, {StudyItem: word("c")}}
	eligible := map[StudyItem]bool{word("a"): true, word("b"): false, word("c"): true}

	updated, changed, err := TopUpStudyDayPlanNewWords(plan, ordered, eligible, 2)
	require.NoError(t, err)
	require.True(t, changed)
	seen := map[string]StudyDayPlanItem{}
	var lemmas []string
	for _, item := range updated.Items {
		if item.Kind == StudyDayPlanNewWord {
			lemmas = append(lemmas, item.Item.CanonicalLemma)
			seen[item.Item.CanonicalLemma] = item
		}
	}
	assert.Equal(t, []string{"a", "c"}, lemmas, "reading order fills the setting; ineligible candidates are skipped")
	assert.Equal(t, "n1", seen["a"].ID, "an existing entry keeps its row")
	assert.Empty(t, seen["c"].ID, "a new entry has no ID until the store inserts it")
	assert.Equal(t, int64(0), plan.Items[0].Position, "the input plan is not mutated")
	assert.Equal(t, 2, updated.PlannedNewWords())

	unchanged, changed, err := TopUpStudyDayPlanNewWords(updated, ordered, eligible, 1)
	require.NoError(t, err)
	assert.False(t, changed, "a plan already at the setting takes nothing")
	assert.Equal(t, updated, unchanged)

	zero, changed, err := TopUpStudyDayPlanNewWords(plan, ordered, eligible, 0)
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, plan, zero)
}

func TestTopUpStudyDayPlanNewWordsCountsCompletedAndRestoresStatusTombstones(t *testing.T) {
	t.Parallel()
	word := func(lemma string) StudyItem { return WordItem("de", lemma, "NOUN", "") }
	now := berlin(11, 25, 9, 0)
	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{
		{ID: "done", Position: 1 << 32, Kind: StudyDayPlanNewWord, Item: word("a"), CompletedAt: now},
		{ID: "removed", Position: 2 << 32, Kind: StudyDayPlanNewWord, Item: word("b"), RemovedAt: now, RemovedReason: StudyDayPlanRemovedStatus},
	}}
	ordered := []StudyCandidate{{StudyItem: word("a")}, {StudyItem: word("b")}, {StudyItem: word("c")}}
	eligible := map[StudyItem]bool{word("a"): true, word("b"): true, word("c"): true}

	updated, changed, err := TopUpStudyDayPlanNewWords(plan, ordered, eligible, 3)
	require.NoError(t, err)
	require.True(t, changed)
	assert.Equal(t, 3, updated.PlannedNewWords(), "a completed entry counts toward the setting")
	restored := planItemByLemma(updated, "b")
	assert.Equal(t, "removed", restored.ID, "a removed entry is restored in its own row")
	assert.True(t, restored.RemovedAt.IsZero())
	assert.Empty(t, restored.RemovedReason)
	assert.True(t, restored.Active())
	assert.True(t, planItemByLemma(updated, "a").CompletedAt.Equal(now), "a completed entry keeps its mark")
	assert.True(t, planItemByLemma(updated, "c").Active())
}

func planItemByLemma(plan StudyDayPlan, lemma string) StudyDayPlanItem {
	for _, item := range plan.Items {
		if item.Item.CanonicalLemma == lemma {
			return item
		}
	}
	return StudyDayPlanItem{}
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

func TestStudyDayPlanNewWordsTopUpAllowedChecksTheGuards(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	plan := StudyDayPlan{Language: "de"}
	assert.True(t, StudyDayPlanNewWordsTopUpAllowed(plan, StudyStatusAcquiring, 10))

	plan.StartedAt = now
	assert.False(t, StudyDayPlanNewWordsTopUpAllowed(plan, StudyStatusAcquiring, 10), "a started plan skips the top-up")
	plan.StartedAt = time.Time{}
	assert.False(t, StudyDayPlanNewWordsTopUpAllowed(plan, StudyStatusMaintaining, 10), "Maintaining skips the top-up")
	assert.False(t, StudyDayPlanNewWordsTopUpAllowed(plan, StudyStatusPaused, 10), "Paused skips the top-up")
	assert.False(t, StudyDayPlanNewWordsTopUpAllowed(plan, StudyStatusAcquiring, 0), "a zero setting skips the top-up")
}

func TestTopUpStudyDayPlanNewWordsDoesNotReplaceASectionSevenRemoval(t *testing.T) {
	t.Parallel()
	word := func(lemma string) StudyItem { return WordItem("de", lemma, "NOUN", "") }
	now := berlin(11, 25, 9, 0)
	removedReasons := []StudyDayPlanRemovalReason{
		StudyDayPlanRemovedDiscarded, StudyDayPlanRemovedHeld, StudyDayPlanRemovedWithdrawn,
		StudyDayPlanRemovedReintroduced, StudyDayPlanRemovedIneligible,
	}
	for _, reason := range removedReasons {
		t.Run(string(reason), func(t *testing.T) {
			t.Parallel()
			plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{
				{ID: "active", Position: 0, Kind: StudyDayPlanNewWord, Item: word("a")},
				{ID: "removed", Position: 1 << 32, Kind: StudyDayPlanNewWord, Item: word("b"), RemovedAt: now, RemovedReason: reason},
			}}
			assert.Equal(t, 2, plan.PlannedNewWords(), "a §7 removal keeps its setting slot")
			ordered := []StudyCandidate{{StudyItem: word("a")}, {StudyItem: word("b")}, {StudyItem: word("c")}}
			eligible := map[StudyItem]bool{word("a"): true, word("b"): true, word("c"): true}

			unchanged, changed, err := TopUpStudyDayPlanNewWords(plan, ordered, eligible, 2)
			require.NoError(t, err)
			assert.False(t, changed, "the removed word's slot is not refilled")
			assert.Equal(t, plan, unchanged)

			raised, changed, err := TopUpStudyDayPlanNewWords(plan, ordered, eligible, 3)
			require.NoError(t, err)
			require.True(t, changed)
			assert.Equal(t, reason, planItemByLemma(raised, "b").RemovedReason, "a §7 removal is never restored by top-up")
			assert.True(t, planItemByLemma(raised, "c").Active(), "the next ready candidate fills a new slot")
			assert.Equal(t, 3, raised.PlannedNewWords())
		})
	}
}

func TestTopUpStudyDayPlanNewWordsRestoresStatusTombstoneAndFreesItsSlot(t *testing.T) {
	t.Parallel()
	word := func(lemma string) StudyItem { return WordItem("de", lemma, "NOUN", "") }
	now := berlin(11, 25, 9, 0)
	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{
		{ID: "active", Position: 0, Kind: StudyDayPlanNewWord, Item: word("a")},
		{ID: "tombstone", Position: 1 << 32, Kind: StudyDayPlanNewWord, Item: word("b"), RemovedAt: now, RemovedReason: StudyDayPlanRemovedStatus},
	}}
	assert.Equal(t, 1, plan.PlannedNewWords(), "a status tombstone frees its slot")
	ordered := []StudyCandidate{{StudyItem: word("a")}, {StudyItem: word("b")}, {StudyItem: word("c")}}
	eligible := map[StudyItem]bool{word("a"): true, word("b"): true, word("c"): true}
	updated, changed, err := TopUpStudyDayPlanNewWords(plan, ordered, eligible, 2)
	require.NoError(t, err)
	require.True(t, changed)
	restored := planItemByLemma(updated, "b")
	assert.Equal(t, "tombstone", restored.ID)
	assert.True(t, restored.Active(), "the status-tombstoned row is restored")
	assert.Equal(t, 2, updated.PlannedNewWords())
}

func assertTopUpKeepsRemovedNewWordSlot(t *testing.T, reason StudyDayPlanRemovalReason, kept string) {
	t.Helper()
	word := func(lemma string) StudyItem { return WordItem("de", lemma, "NOUN", "") }
	now := berlin(11, 25, 9, 0)
	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{
		{ID: "active", Position: 0, Kind: StudyDayPlanNewWord, Item: word("a")},
		{ID: "tombstone", Position: 1 << 32, Kind: StudyDayPlanNewWord, Item: word("b"), RemovedAt: now, RemovedReason: reason},
	}}
	assert.Equal(t, 2, plan.PlannedNewWords(), kept)
	ordered := []StudyCandidate{{StudyItem: word("a")}, {StudyItem: word("b")}, {StudyItem: word("c")}}
	eligible := map[StudyItem]bool{word("a"): true, word("b"): true, word("c"): true}

	unchanged, changed, err := TopUpStudyDayPlanNewWords(plan, ordered, eligible, 2)
	require.NoError(t, err)
	assert.False(t, changed, "nothing replaces "+kept)
	assert.Equal(t, plan, unchanged)

	raised, changed, err := TopUpStudyDayPlanNewWords(plan, ordered, eligible, 3)
	require.NoError(t, err)
	require.True(t, changed)
	assert.Equal(t, reason, planItemByLemma(raised, "b").RemovedReason, "top-up never restores "+kept)
	assert.False(t, planItemByLemma(raised, "b").Active())
	assert.True(t, planItemByLemma(raised, "c").Active(), "only the free slot fills")
	assert.Equal(t, 3, raised.PlannedNewWords())
}

func TestTopUpStudyDayPlanNewWordsKeepsSettingTombstoneInItsSlot(t *testing.T) {
	t.Parallel()
	assertTopUpKeepsRemovedNewWordSlot(t, StudyDayPlanRemovedSetting, "a setting tombstone")
}

// A word marked known keeps its slot against a top-up so nothing replaces it,
// and a top-up fills only slots beyond it (ADR 0206 §4).
func TestTopUpStudyDayPlanNewWordsKeepsMarkedKnownTombstoneInItsSlot(t *testing.T) {
	t.Parallel()
	assertTopUpKeepsRemovedNewWordSlot(t, StudyDayPlanRemovedMarkedKnown, "a marked-known tombstone")
}

func TestTopUpStudyDayPlanNewWordsAddsNothingWhenSettingTombstonesCoverTheSetting(t *testing.T) {
	t.Parallel()
	word := func(lemma string) StudyItem { return WordItem("de", lemma, "NOUN", "") }
	now := berlin(11, 25, 9, 0)
	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{
		{ID: "n1", Position: 0, Kind: StudyDayPlanNewWord, Item: word("a"), RemovedAt: now, RemovedReason: StudyDayPlanRemovedSetting},
		{ID: "n2", Position: 1 << 32, Kind: StudyDayPlanNewWord, Item: word("b"), RemovedAt: now, RemovedReason: StudyDayPlanRemovedSetting},
	}}
	ordered := []StudyCandidate{{StudyItem: word("a")}, {StudyItem: word("b")}, {StudyItem: word("c")}}
	eligible := map[StudyItem]bool{word("a"): true, word("b"): true, word("c"): true}
	updated, changed, err := TopUpStudyDayPlanNewWords(plan, ordered, eligible, 2)
	require.NoError(t, err)
	assert.False(t, changed, "setting tombstones covering the setting leave top-up with nothing to add or restore")
	assert.Equal(t, plan, updated)
	assert.Equal(t, 2, updated.PlannedNewWords())
}

func TestTopUpStudyDayPlanNewWordsLeavesShownAndProductionEntriesAlone(t *testing.T) {
	t.Parallel()
	word := func(lemma string) StudyItem { return WordItem("de", lemma, "NOUN", "") }
	now := berlin(11, 25, 9, 0)
	shown := StudyDayPlanItem{ID: "shown", Position: 1 << 32, Kind: StudyDayPlanNewWord, Item: word("shown"), ShownAt: now}
	production := StudyDayPlanItem{ID: "prod", Position: 2 << 32, Kind: StudyDayPlanProductionReview, Item: word("prod")}
	review := StudyDayPlanItem{ID: "r1", Position: 0, Kind: StudyDayPlanReview, Item: word("review")}
	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{review, shown, production}}
	ordered := []StudyCandidate{{StudyItem: word("added")}}
	eligible := map[StudyItem]bool{word("added"): true}

	updated, changed, err := TopUpStudyDayPlanNewWords(plan, ordered, eligible, 2)
	require.NoError(t, err)
	require.True(t, changed)
	require.Len(t, updated.Items, 4)
	byID := map[string]StudyDayPlanItem{}
	for _, item := range updated.Items {
		byID[item.ID] = item
	}
	assert.Equal(t, int64(0), byID["r1"].Position, "a recognition review keeps its anchor position")
	assert.Equal(t, shown.Position, byID["shown"].Position, "a shown entry keeps its position")
	assert.True(t, byID["shown"].ShownAt.Equal(now), "a shown entry keeps its marks")
	assert.Equal(t, StudyDayPlanProductionReview, byID["prod"].Kind)
	assert.Equal(t, production.Item, byID["prod"].Item, "a Production entry is left in the plan")
	assert.Equal(t, 2, updated.PlannedNewWords())
}

func TestTopUpStudyDayPlanNewWordsDoesNotRestoreARemovedShownEntry(t *testing.T) {
	t.Parallel()
	word := func(lemma string) StudyItem { return WordItem("de", lemma, "NOUN", "") }
	now := berlin(11, 25, 9, 0)
	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{
		{ID: "shown", Position: 0, Kind: StudyDayPlanNewWord, Item: word("a"), ShownAt: now, RemovedAt: now, RemovedReason: StudyDayPlanRemovedSetting},
	}}
	updated, changed, err := TopUpStudyDayPlanNewWords(plan, []StudyCandidate{{StudyItem: word("a")}}, map[StudyItem]bool{word("a"): true}, 5)
	require.NoError(t, err)
	assert.False(t, changed)
	assert.False(t, updated.Items[0].RemovedAt.IsZero(), "a removed shown row is left as it is")
}

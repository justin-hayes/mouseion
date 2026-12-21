package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func statusPlanReview(id string, position int64) StudyDayPlanItem {
	return StudyDayPlanItem{ID: id, Position: position, Kind: StudyDayPlanReview, Item: WordItem("de", id, "NOUN", "")}
}

func statusPlanNewWord(id string, position int64) StudyDayPlanItem {
	return StudyDayPlanItem{ID: id, Position: position, Kind: StudyDayPlanNewWord, Item: WordItem("de", id, "NOUN", "")}
}

func statusPlanProduction(id, lemma string, position int64, kind StudyDayPlanItemKind) StudyDayPlanItem {
	return StudyDayPlanItem{ID: id, Position: position, Kind: kind, Item: WordItem("de", lemma, "NOUN", "")}
}

func statusProductionWord(lemma, progressID, productionID string, mature bool, choice StudyProductionChoice, mass float64, usable bool) StudyProductionPlanWord {
	progress := StudyProgress{ID: progressID, StudyItem: WordItem("de", lemma, "NOUN", "")}
	progress.Memory.State, progress.Memory.ScheduledDays = StudyStateReview, 1
	if mature {
		progress.Memory.ScheduledDays = MatureDays
	}
	production := ProductionProgress{}
	if productionID != "" {
		production = ProductionProgress{ID: productionID, ProgressID: progressID}
	}
	return StudyProductionPlanWord{
		Progress: progress, Production: production,
		Eligibility:       StudyProductionEligibility{Choice: choice, FrequencyMass: mass},
		HasUsableSentence: usable,
	}
}

func statusPlanByID(plan StudyDayPlan) map[string]StudyDayPlanItem {
	byID := make(map[string]StudyDayPlanItem, len(plan.Items))
	for _, item := range plan.Items {
		byID[item.ID] = item
	}
	return byID
}

func TestRecomputeStudyDayPlanForStatusSameStatusIsNoOp(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{
		statusPlanReview("r1", 0),
		statusPlanNewWord("n1", 7),
		statusPlanNewWord("n2", 3),
	}}
	same, err := RecomputeStudyDayPlanForStatus(plan, StudyStatusAcquiring, StudyStatusAcquiring, 10, []StudyItem{WordItem("de", "n3", "NOUN", "")}, nil, now)
	require.NoError(t, err)
	assert.Equal(t, plan, same, "the same status changes nothing and does not re-spread")
}

func TestRecomputeStudyDayPlanForStatusAcquiringToMaintainingRemovesUnshownNewWords(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	shownAt := now.Add(time.Minute)
	items := []StudyDayPlanItem{
		statusPlanReview("r1", 0),
		statusPlanNewWord("n1", 1<<32),
		statusPlanNewWord("n2", 2<<32),
		statusPlanNewWord("n3", 3<<32),
		statusPlanProduction("p1", "p1", 4<<32, StudyDayPlanProductionReview),
		statusPlanReview("r2", 5<<32),
	}
	items[1].ShownAt = shownAt     // n1 shown stays
	items[2].CompletedAt = shownAt // n2 completed stays
	plan := StudyDayPlan{Language: "de", Items: items}
	updated, err := RecomputeStudyDayPlanForStatus(plan, StudyStatusAcquiring, StudyStatusMaintaining, 10, nil, nil, now)
	require.NoError(t, err)
	byID := statusPlanByID(updated)
	assert.True(t, byID["n1"].Active(), "a shown new word stays")
	assert.False(t, byID["n2"].CompletedAt.IsZero(), "a completed new word stays completed")
	assert.Empty(t, byID["n2"].RemovedReason, "a completed new word is not removed")
	assert.Equal(t, StudyDayPlanRemovedStatus, byID["n3"].RemovedReason)
	assert.True(t, now.Equal(byID["n3"].RemovedAt))
	assert.Equal(t, int64(3)<<32, byID["n3"].Position, "the tombstone keeps its position")
	assert.True(t, byID["p1"].Active(), "Production entries stay active")
	assert.Equal(t, int64(0), byID["r1"].Position)
	assert.Equal(t, int64(5)<<32, byID["r2"].Position, "reviews never move")
	assert.Equal(t, int64(1)<<32, byID["n1"].Position, "shown entries never move")
	assert.Equal(t, int64(2)<<32, byID["n2"].Position, "completed entries never move")
	positions := map[int64]bool{}
	for _, item := range updated.Items {
		assert.False(t, positions[item.Position])
		positions[item.Position] = true
	}
}

func TestRecomputeStudyDayPlanForStatusMaintainingToAcquiringRestoresAndFillsNewWords(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	statusAt := now.Add(time.Minute)
	items := []StudyDayPlanItem{
		statusPlanReview("r1", 0),
		statusPlanNewWord("n1", 1<<32),
		statusPlanNewWord("n2", 2<<32),
		statusPlanNewWord("n3", 3<<32),
		statusPlanNewWord("n4", 4<<32),
		statusPlanProduction("p1", "p1", 5<<32, StudyDayPlanProductionReview),
		statusPlanReview("r2", 6<<32),
	}
	items[1].RemovedAt, items[1].RemovedReason = statusAt, StudyDayPlanRemovedStatus
	items[2].RemovedAt, items[2].RemovedReason = statusAt, StudyDayPlanRemovedStatus
	items[3].RemovedAt, items[3].RemovedReason = statusAt, StudyDayPlanRemovedStatus
	items[4].RemovedAt, items[4].RemovedReason = statusAt, StudyDayPlanRemovedDiscarded
	plan := StudyDayPlan{Language: "de", Items: items}
	// n1 and n2 are still ready; n3 is no longer ready. The setting has room
	// for one more beyond n4's slot and n1/n2.
	candidates := []StudyItem{
		WordItem("de", "n2", "NOUN", ""), WordItem("de", "n1", "NOUN", ""),
		WordItem("de", "n4", "NOUN", ""), WordItem("de", "n5", "NOUN", ""),
		WordItem("de", "n6", "NOUN", ""),
	}
	updated, err := RecomputeStudyDayPlanForStatus(plan, StudyStatusMaintaining, StudyStatusAcquiring, 4, candidates, nil, now)
	require.NoError(t, err)
	byID := statusPlanByID(updated)
	assert.True(t, byID["n1"].Active(), "a ready status tombstone restores")
	assert.True(t, byID["n2"].Active(), "the next ready status tombstone restores")
	assert.Equal(t, StudyDayPlanRemovedStatus, byID["n3"].RemovedReason, "a tombstone no longer ready stays")
	assert.Equal(t, StudyDayPlanRemovedDiscarded, byID["n4"].RemovedReason, "another reason's tombstone is not restored")
	assert.True(t, byID["p1"].Active(), "Maintaining to Acquiring does not remove Production")
	var added []string
	activeNew := 0
	totalNewWords := 0
	for _, item := range updated.Items {
		if item.Kind != StudyDayPlanNewWord {
			continue
		}
		totalNewWords++
		if item.Active() {
			activeNew++
			if item.ID == "" {
				added = append(added, item.Item.CanonicalLemma)
			}
		}
	}
	assert.Equal(t, []string{"n5"}, added, "the loader fills the remaining room without duplicating identities")
	assert.Equal(t, int64(0), byID["r1"].Position)
	assert.Equal(t, int64(6)<<32, byID["r2"].Position, "reviews never move")
	assert.Equal(t, int64(4)<<32, byID["n4"].Position, "a discarded tombstone keeps its place")
	// n1, n2 and n5 are active; n4's discarded slot still counts; n3's status
	// tombstone was skipped because its word is no longer ready.
	assert.Equal(t, 3, activeNew)
	assert.Equal(t, 5, totalNewWords, "n5 is a new row; no existing identity is duplicated")
}

func TestRecomputeStudyDayPlanForStatusPausingRemovesUnshownNewWordsAndProduction(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	shownAt := now.Add(time.Minute)
	items := []StudyDayPlanItem{
		statusPlanReview("r1", 0),
		statusPlanNewWord("n1", 1<<32),
		statusPlanNewWord("n2", 2<<32),
		statusPlanProduction("p1", "p1", 3<<32, StudyDayPlanProductionReview),
		statusPlanProduction("p2", "p2", 4<<32, StudyDayPlanFirstProduction),
		statusPlanProduction("p3", "p3", 5<<32, StudyDayPlanFirstProduction),
		statusPlanReview("r2", 6<<32),
	}
	items[1].ShownAt = shownAt     // shown new word stays
	items[4].ShownAt = shownAt     // shown Production stays
	items[5].CompletedAt = shownAt // completed Production stays
	plan := StudyDayPlan{Language: "de", Items: items}
	for _, previous := range []StudyStatus{StudyStatusAcquiring, StudyStatusMaintaining} {
		updated, err := RecomputeStudyDayPlanForStatus(plan, previous, StudyStatusPaused, 10, nil, nil, now)
		require.NoError(t, err)
		byID := statusPlanByID(updated)
		assert.True(t, byID["n1"].Active(), "shown new word stays")
		assert.Equal(t, StudyDayPlanRemovedStatus, byID["n2"].RemovedReason, "unshown new word leaves")
		assert.Equal(t, now.UTC(), byID["n2"].RemovedAt)
		assert.Equal(t, StudyDayPlanRemovedStatus, byID["p1"].RemovedReason, "unshown Production review leaves")
		assert.True(t, byID["p2"].Active(), "shown Production stays")
		assert.False(t, byID["p3"].CompletedAt.IsZero(), "completed Production stays completed")
		assert.Empty(t, byID["p3"].RemovedReason, "completed Production is not removed")
		assert.Equal(t, int64(0), byID["r1"].Position)
		assert.Equal(t, int64(6)<<32, byID["r2"].Position, "reviews never move")
		assert.Equal(t, int64(1)<<32, byID["n1"].Position)
	}
}

func TestRecomputeStudyDayPlanForStatusUnpausingRestoresProductionWithoutSynthesisingReviews(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	statusAt := now.Add(time.Minute)
	items := []StudyDayPlanItem{
		statusPlanReview("r1", 0),
		statusPlanProduction("p1", "review", 1<<32, StudyDayPlanProductionReview),
		statusPlanProduction("p2", "lapsed", 2<<32, StudyDayPlanProductionReview),
		statusPlanProduction("p3", "excluded", 3<<32, StudyDayPlanProductionReview),
		statusPlanProduction("p4", "first", 4<<32, StudyDayPlanFirstProduction),
		statusPlanProduction("p5", "nocue", 5<<32, StudyDayPlanFirstProduction),
		statusPlanProduction("p6", "done", 6<<32, StudyDayPlanFirstProduction),
		statusPlanReview("r2", 7<<32),
	}
	for i := range items {
		if items[i].Kind == StudyDayPlanProductionReview || items[i].Kind == StudyDayPlanFirstProduction {
			if items[i].ID != "p6" {
				items[i].RemovedAt, items[i].RemovedReason = statusAt, StudyDayPlanRemovedStatus
			}
		}
	}
	items[6].CompletedAt = statusAt
	plan := StudyDayPlan{Language: "de", Items: items}
	words := []StudyProductionPlanWord{
		statusProductionWord("review", "w1", "prod1", true, StudyProductionInclude, 0, true),
		statusProductionWord("lapsed", "w2", "prod2", false, StudyProductionInclude, 0, true),
		statusProductionWord("excluded", "w3", "prod3", true, StudyProductionExclude, 0, true),
		statusProductionWord("first", "w4", "", true, StudyProductionInclude, 0, true),
		statusProductionWord("nocue", "w5", "", true, StudyProductionInclude, 0, false),
		statusProductionWord("done", "w6", "", true, StudyProductionInclude, 0, true),
		// Absent from the morning plan: must never add a production review.
		statusProductionWord("morning-absent", "w7", "prod7", true, StudyProductionInclude, 0, true),
		// A fresh first-production slot candidate.
		statusProductionWord("fresh", "w8", "", true, StudyProductionInclude, 0, true),
	}
	for _, target := range []StudyStatus{StudyStatusMaintaining, StudyStatusAcquiring} {
		updated, err := RecomputeStudyDayPlanForStatus(plan, StudyStatusPaused, target, 10, []StudyItem{WordItem("de", "new", "NOUN", "")}, words, now)
		require.NoError(t, err)
		byID := statusPlanByID(updated)
		assert.True(t, byID["p1"].Active(), "eligible Production review restores")
		assert.Equal(t, StudyDayPlanRemovedStatus, byID["p2"].RemovedReason, "a lapsed word stays out")
		assert.Equal(t, StudyDayPlanRemovedStatus, byID["p3"].RemovedReason, "an excluded word stays out")
		assert.True(t, byID["p4"].Active(), "eligible first attempt restores")
		assert.Equal(t, StudyDayPlanRemovedStatus, byID["p5"].RemovedReason, "a word without a usable cue stays out")
		assert.False(t, byID["p6"].CompletedAt.IsZero(), "a completed entry stays completed")
		var productionReviews, firstProductions []string
		for _, item := range updated.Items {
			if item.Kind == StudyDayPlanProductionReview && item.Active() {
				productionReviews = append(productionReviews, item.Item.CanonicalLemma)
			}
			if item.Kind == StudyDayPlanFirstProduction && item.Active() {
				firstProductions = append(firstProductions, item.Item.CanonicalLemma)
			}
		}
		assert.Equal(t, []string{"review"}, productionReviews, "no Production review is synthesised for a word absent from the morning plan")
		assert.ElementsMatch(t, []string{"first", "fresh"}, firstProductions, "the unused first-attempt slot fills from ready candidates; the completed entry counts towards the cap")
		if target == StudyStatusAcquiring {
			var newWords []string
			for _, item := range updated.Items {
				if item.Kind == StudyDayPlanNewWord && item.Active() {
					newWords = append(newWords, item.Item.CanonicalLemma)
				}
			}
			assert.Equal(t, []string{"new"}, newWords, "Acquiring also restores and fills new words")
		} else {
			for _, item := range updated.Items {
				assert.NotEqual(t, StudyDayPlanNewWord, item.Kind, "Maintaining adds no new words")
			}
		}
		assert.Equal(t, int64(0), byID["r1"].Position)
		assert.Equal(t, int64(7)<<32, byID["r2"].Position)
	}
}

func TestRecomputeStudyDayPlanForStatusFirstProductionFillOrderAndCap(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	statusAt := now.Add(time.Minute)
	items := []StudyDayPlanItem{
		statusPlanReview("r1", 0),
		statusPlanProduction("p1", "alpha", 1<<32, StudyDayPlanFirstProduction),
		statusPlanProduction("p2", "beta", 2<<32, StudyDayPlanFirstProduction),
		statusPlanProduction("p3", "gamma", 3<<32, StudyDayPlanFirstProduction),
		statusPlanProduction("p4", "delta", 4<<32, StudyDayPlanFirstProduction),
	}
	for i := 1; i < len(items); i++ {
		items[i].RemovedAt, items[i].RemovedReason = statusAt, StudyDayPlanRemovedStatus
	}
	items[3].CompletedAt = statusAt
	plan := StudyDayPlan{Language: "de", Items: items}
	// Only one slot is free (four existing first-production rows count,
	// including the completed and tombstoned ones). Include comes first.
	words := []StudyProductionPlanWord{
		statusProductionWord("alpha", "a", "", true, StudyProductionInclude, 0, true),
		statusProductionWord("beta", "b", "", true, StudyProductionInclude, 0, true),
		statusProductionWord("gamma", "c", "", true, StudyProductionInclude, 0, true),
		statusProductionWord("delta", "d", "", true, StudyProductionInclude, 0, true),
		statusProductionWord("low", "e", "", true, StudyProductionInclude, 0, true),
		statusProductionWord("high", "f", "", true, "", 5e4, true),
		statusProductionWord("zeta", "g", "", true, StudyProductionInclude, 0, true),
		statusProductionWord("ignored", "h", "", true, StudyProductionExclude, 0, true),
		statusProductionWord("notmature", "i", "", false, StudyProductionInclude, 0, true),
		statusProductionWord("hasprogress", "j", "prod", true, StudyProductionInclude, 0, true),
	}
	updated, err := RecomputeStudyDayPlanForStatus(plan, StudyStatusPaused, StudyStatusMaintaining, 10, nil, words, now)
	require.NoError(t, err)
	var first []StudyDayPlanItem
	for _, item := range updated.Items {
		if item.Kind == StudyDayPlanFirstProduction {
			first = append(first, item)
		}
	}
	require.Len(t, first, FirstProductionsPerDay, "the cap counts completed and tombstoned rows")
	restoredIDs := []string{}
	added := ""
	for _, item := range first {
		if item.ID == "" {
			added = item.Item.CanonicalLemma
			continue
		}
		restoredIDs = append(restoredIDs, item.ID)
	}
	assert.ElementsMatch(t, []string{"p1", "p2", "p3", "p4"}, restoredIDs, "existing rows keep their identity")
	assert.Equal(t, "low", added, "include choices come before the higher-frequency unchosen word, in Study-key order")
}

func TestRecomputeStudyDayPlanForStatusRestoreEligibilityByKindAndZeroSetting(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	statusAt := now.Add(time.Minute)
	items := []StudyDayPlanItem{
		statusPlanReview("r1", 0),
		statusPlanProduction("p1", "noprod", 1<<32, StudyDayPlanProductionReview),
		statusPlanProduction("p2", "hasprod", 2<<32, StudyDayPlanFirstProduction),
		statusPlanProduction("p3", "eligible", 3<<32, StudyDayPlanFirstProduction),
		statusPlanNewWord("n1", 4<<32),
	}
	for _, index := range []int{1, 2, 3, 4} {
		items[index].RemovedAt, items[index].RemovedReason = statusAt, StudyDayPlanRemovedStatus
	}
	plan := StudyDayPlan{Language: "de", Items: items}
	words := []StudyProductionPlanWord{
		statusProductionWord("noprod", "w1", "", true, StudyProductionInclude, 0, true),
		statusProductionWord("hasprod", "w2", "prod2", true, StudyProductionInclude, 0, true),
		statusProductionWord("eligible", "w3", "", true, StudyProductionInclude, 0, true),
	}
	updated, err := RecomputeStudyDayPlanForStatus(plan, StudyStatusPaused, StudyStatusMaintaining, 0, nil, words, now)
	require.NoError(t, err)
	byID := statusPlanByID(updated)
	assert.Equal(t, StudyDayPlanRemovedStatus, byID["p1"].RemovedReason, "a Production review without Production progress stays out")
	assert.Equal(t, StudyDayPlanRemovedStatus, byID["p2"].RemovedReason, "a first attempt whose word now has Production progress stays out")
	assert.True(t, byID["p3"].Active(), "an eligible first attempt restores")
	assert.False(t, byID["n1"].Active(), "Maintaining adds no new words")

	zero, err := RecomputeStudyDayPlanForStatus(plan, StudyStatusMaintaining, StudyStatusAcquiring, 0, []StudyItem{WordItem("de", "n1", "NOUN", "")}, nil, now)
	require.NoError(t, err)
	assert.False(t, statusPlanByID(zero)["n1"].Active(), "setting zero restores no new words")
}

func TestRecomputeStudyDayPlanForStatusFirstProductionCapLeavesNoRoom(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	statusAt := now.Add(time.Minute)
	items := []StudyDayPlanItem{statusPlanReview("r1", 0)}
	for i, lemma := range []string{"a", "b", "c", "d", "e"} {
		item := statusPlanProduction("p"+lemma, lemma, int64(i+1)<<32, StudyDayPlanFirstProduction)
		if i == 4 {
			item.CompletedAt = statusAt
		}
		items = append(items, item)
	}
	plan := StudyDayPlan{Language: "de", Items: items}
	words := []StudyProductionPlanWord{statusProductionWord("fresh", "w", "", true, StudyProductionInclude, 0, true)}
	updated, err := RecomputeStudyDayPlanForStatus(plan, StudyStatusPaused, StudyStatusMaintaining, 10, nil, words, now)
	require.NoError(t, err)
	assert.Equal(t, plan, updated, "five existing first-attempt rows leave no slot to fill")

	items[1].RemovedAt, items[1].RemovedReason = statusAt, StudyDayPlanRemovedStatus
	plan.Items = items
	updated, err = RecomputeStudyDayPlanForStatus(plan, StudyStatusPaused, StudyStatusMaintaining, 10, nil, words, now)
	require.NoError(t, err)
	assert.Equal(t, plan, updated, "the cap counts tombstoned rows too")

	emptyPrevious, err := RecomputeStudyDayPlanForStatus(StudyDayPlan{
		Language: "de",
		Items:    []StudyDayPlanItem{statusPlanNewWord("n1", 0)},
	}, "", StudyStatusMaintaining, 10, nil, nil, now)
	require.NoError(t, err)
	assert.Equal(t, StudyDayPlanRemovedStatus, emptyPrevious.Items[0].RemovedReason, "an empty previous status is Acquiring")
}

func TestRecomputeStudyDayPlanForStatusRestoresSettingTombstonesFromTheLoader(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	statusAt := now.Add(time.Minute)
	items := []StudyDayPlanItem{
		statusPlanReview("r1", 0),
		statusPlanNewWord("n1", 1<<32),
		statusPlanNewWord("n2", 2<<32),
	}
	for i := 1; i < len(items); i++ {
		items[i].RemovedAt, items[i].RemovedReason = statusAt, StudyDayPlanRemovedSetting
	}
	plan := StudyDayPlan{Language: "de", Items: items}
	candidates := []StudyItem{
		WordItem("de", "n1", "NOUN", ""), WordItem("de", "n2", "NOUN", ""),
		WordItem("de", "n3", "NOUN", ""),
	}
	restored, err := RecomputeStudyDayPlanForStatus(plan, StudyStatusMaintaining, StudyStatusAcquiring, 5, candidates, nil, now)
	require.NoError(t, err)
	byID := statusPlanByID(restored)
	assert.True(t, byID["n1"].Active(), "the first setting tombstone restores its original row")
	assert.True(t, byID["n2"].Active(), "the second setting tombstone restores its original row")
	added := 0
	for _, item := range restored.Items {
		if item.Kind == StudyDayPlanNewWord && item.Item.CanonicalLemma == "n3" {
			assert.True(t, item.Active())
			added++
		}
	}
	assert.Equal(t, 1, added, "one more ready candidate fills the remaining slot")
	assert.Len(t, planNewWordItemsForTest(restored), 3, "no duplicate identity is created")
}

func statusMarkedKnownRecord(lemma, progressID, productionID string) StudyProgress {
	word := statusProductionWord(lemma, progressID, productionID, true, StudyProductionInclude, 0, true)
	word.Progress.Held = true
	word.Progress.RecognitionOnlyHold = true
	return word.Progress
}

// Pausing removed an unshown Production entry, a recognition review's Discard
// and a replacement Mark leave the word recognition-only held, and resuming the
// same day must not reopen the removed Production entry (ADR 0207 §§3-4).
func TestRecomputeStudyDayPlanForStatusPauseResumeDoesNotReopenMarkedKnownProduction(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	items := []StudyDayPlanItem{
		statusPlanReview("r1", 0),
		statusPlanProduction("p1", "marked", 1<<32, StudyDayPlanProductionReview),
		statusPlanProduction("p2", "unmarked", 2<<32, StudyDayPlanProductionReview),
	}
	items[0].Item = WordItem("de", "marked", "NOUN", "")
	plan := StudyDayPlan{Language: "de", Items: items}
	paused, err := RecomputeStudyDayPlanForStatus(plan, StudyStatusAcquiring, StudyStatusPaused, 10, nil, nil, now)
	require.NoError(t, err)
	pausedByID := statusPlanByID(paused)
	require.Equal(t, StudyDayPlanRemovedStatus, pausedByID["p1"].RemovedReason)
	require.True(t, pausedByID["r1"].Active())

	// Discard from the recognition review removed r1, then a Mark replaced the
	// Discard (recognition-only hold). The word's unshown Production entry stays
	// a status tombstone through the same-day resume.
	paused.Items[0].RemovedAt, paused.Items[0].RemovedReason = now.Add(time.Minute), StudyDayPlanRemovedDiscarded
	marked := StudyProductionPlanWord{
		Progress:          statusMarkedKnownRecord("marked", "w1", "prod1"),
		Production:        ProductionProgress{ID: "prod1", ProgressID: "w1"},
		Eligibility:       StudyProductionEligibility{Choice: StudyProductionInclude},
		HasUsableSentence: true,
	}
	unmarked := statusProductionWord("unmarked", "w2", "prod2", true, StudyProductionInclude, 0, true)
	for _, target := range []StudyStatus{StudyStatusMaintaining, StudyStatusAcquiring} {
		updated, err := RecomputeStudyDayPlanForStatus(paused, StudyStatusPaused, target, 10, nil, []StudyProductionPlanWord{marked, unmarked}, now)
		require.NoError(t, err)
		byID := statusPlanByID(updated)
		assert.Equal(t, StudyDayPlanRemovedStatus, byID["p1"].RemovedReason, "the Marked known word's removed Production entry stays removed")
		assert.True(t, byID["p1"].RemovedAt.Equal(now.UTC()))
		assert.True(t, byID["p2"].Active(), "an eligible unmarked Production entry still restores")
	}
}

// An existing recognition-only Marked known word over a status-tombstoned
// Production entry keeps that entry removed on a same-day status recompute
// (ADR 0207 §4).
func TestRecomputeStudyDayPlanForStatusDoesNotReopenPreExistingMarkedKnownProduction(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	statusAt := now.Add(time.Minute)
	items := []StudyDayPlanItem{
		statusPlanReview("r1", 0),
		statusPlanProduction("p1", "marked", 1<<32, StudyDayPlanFirstProduction),
		statusPlanProduction("p2", "unmarked", 2<<32, StudyDayPlanFirstProduction),
	}
	items[1].RemovedAt, items[1].RemovedReason = statusAt, StudyDayPlanRemovedStatus
	items[2].RemovedAt, items[2].RemovedReason = statusAt, StudyDayPlanRemovedStatus
	plan := StudyDayPlan{Language: "de", Items: items}
	marked := StudyProductionPlanWord{
		Progress:          statusMarkedKnownRecord("marked", "w1", ""),
		Eligibility:       StudyProductionEligibility{Choice: StudyProductionInclude},
		HasUsableSentence: true,
	}
	unmarked := statusProductionWord("unmarked", "w2", "", true, StudyProductionInclude, 0, true)
	for _, target := range []StudyStatus{StudyStatusMaintaining, StudyStatusAcquiring} {
		updated, err := RecomputeStudyDayPlanForStatus(plan, StudyStatusPaused, target, 10, nil, []StudyProductionPlanWord{marked, unmarked}, now)
		require.NoError(t, err)
		byID := statusPlanByID(updated)
		assert.Equal(t, StudyDayPlanRemovedStatus, byID["p1"].RemovedReason, "the pre-existing mark's tombstone stays removed")
		assert.True(t, byID["p2"].Active(), "the unmarked first attempt restores")
		markedEntries := 0
		for _, item := range updated.Items {
			if item.Item.CanonicalLemma == "marked" && item.Kind == StudyDayPlanFirstProduction {
				markedEntries++
			}
		}
		assert.Equal(t, 1, markedEntries, "the fill adds no second first-production entry for the word")
	}
}

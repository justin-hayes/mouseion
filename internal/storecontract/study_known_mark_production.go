package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyKnownMarkProductionScenarios pin ADR 0207 on the shared stores: a mark
// removes only recognition entries and leaves an eligible Production entry and
// its progress alone, mark and unmark Undo touch recognition only, a Discard
// replacing a mark stops both tracks and its same-day Undo restores the mark
// and the entries that Discard itself removed, marking a Discarded word keeps
// today's removed Production entry removed and allows an eligible Production
// entry in the next plan, and an older receipt naming Production entries never
// reopens them.
func studyKnownMarkProductionScenarios() []Scenario {
	return []Scenario{
		{Name: "marking a word known keeps an eligible Production entry, and its Undo leaves Production alone", Run: studyKnownMarkKeepsProductionEntryScenario},
		{Name: "undoing an unmark removes only today's recognition entry and leaves Production alone", Run: studyKnownMarkUnmarkUndoLeavesProductionScenario},
		{Name: "discarding a Marked known word stops both tracks and its Undo restores the mark and the Production entry", Run: studyKnownMarkDiscardReplacementPlanScenario},
		{Name: "undoing a later Discard that replaced a mark restores no entry an earlier Discard removed", Run: studyKnownMarkDiscardReplacementEarlierTombstoneScenario},
		{Name: "marking a Discarded word known keeps today's removed Production entry and plans it next day", Run: studyKnownMarkReplacesDiscardProductionScenario},
		{Name: "undoing an older mark receipt never reopens a Production entry", Run: studyKnownMarkOldReceiptScenario},
	}
}

func planEntryOfKind(t *testing.T, plan domain.StudyDayPlan, kind domain.StudyDayPlanItemKind) domain.StudyDayPlanItem {
	t.Helper()
	for _, item := range plan.Items {
		if item.Item.CanonicalLemma == "haus" && item.Kind == kind {
			return item
		}
	}
	t.Fatalf("plan has no %s entry for haus", kind)
	return domain.StudyDayPlanItem{}
}

func planEntriesForLemma(plan domain.StudyDayPlan) []domain.StudyDayPlanItem {
	var entries []domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Item.CanonicalLemma == "haus" {
			entries = append(entries, item)
		}
	}
	return entries
}

// dueMatureProductionWord puts a Mature word in study with its recognition
// review due at studyReportDay, includes it in Production, and gives it due
// Production review progress when withProductionReview is true (a first
// Production attempt otherwise). Its Review memory carries the due date.
func dueMatureProductionWord(t *testing.T, h Harness, owner string, withProductionReview bool) domain.StudyProgress {
	t.Helper()
	now := studyReportDay
	word := matureProductionPlanWord(t, h, owner, "haus")
	_, err := h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	after := word.Memory
	after.Due = now.Add(-time.Hour)
	after.LastReview = now.Add(-48 * time.Hour)
	after.Reps++
	require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: word.ID, ExpectedReps: word.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: after.LastReview, StudyDay: domain.StudyDay(after.LastReview), After: after,
	}))
	word.Memory = after
	if withProductionReview {
		require.NoError(t, h.StudyProduction().RecordStudyProductionGrade(owner, domain.StudyProductionGradeRecord{
			ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
			ReviewedAt: now.Add(-72 * time.Hour), StudyDay: domain.StudyDay(now.Add(-72 * time.Hour)),
			After: domain.StudyMemory{
				State: domain.StudyStateReview, Due: now.Add(-time.Hour), Stability: 30,
				Difficulty: 5, ScheduledDays: 30, Reps: 1, LastReview: now.Add(-72 * time.Hour),
			},
		}))
	}
	return word
}

func requireProductionUnchanged(t *testing.T, h Harness, owner string, rowsBefore []domain.ProductionProgress, logsBefore map[string][]domain.StudyProductionReviewLog) {
	t.Helper()
	rowsAfter, err := h.StudyProduction().ListStudyProduction(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, rowsBefore, rowsAfter, "Production progress is unchanged")
	for id, before := range logsBefore {
		after, err := h.StudyProduction().ListStudyProductionReviewLog(owner, id)
		require.NoError(t, err)
		assert.Equal(t, before, after, "Production review log %s is unchanged", id)
	}
}

func snapshotProduction(t *testing.T, h Harness, owner string) ([]domain.ProductionProgress, map[string][]domain.StudyProductionReviewLog) {
	t.Helper()
	rows, err := h.StudyProduction().ListStudyProduction(owner, Language)
	require.NoError(t, err)
	logs := make(map[string][]domain.StudyProductionReviewLog, len(rows))
	for _, row := range rows {
		entries, err := h.StudyProduction().ListStudyProductionReviewLog(owner, row.ID)
		require.NoError(t, err)
		logs[row.ID] = entries
	}
	return rows, logs
}

func studyKnownMarkKeepsProductionEntryScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, planStore, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDayPlan(), h.StudyDiscards()
	now := studyReportDay
	word := dueMatureProductionWord(t, h, owner, true)
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	reviewEntry := planEntryOfKind(t, plan, domain.StudyDayPlanReview)
	productionEntry := planEntryOfKind(t, plan, domain.StudyDayPlanProductionReview)
	showAt := now.Add(30 * time.Minute)
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, plan.ID, productionEntry.ID, showAt))
	shown := planEntryOfKind(t, mustStudyDayPlan(t, planStore, owner, now), domain.StudyDayPlanProductionReview)
	require.False(t, shown.ShownAt.IsZero(), "the Production entry is shown before the mark")
	rowsBefore, logsBefore := snapshotProduction(t, h, owner)

	actionAt := now.Add(time.Hour)
	batch, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, actionAt)
	require.NoError(t, err)
	require.Equal(t, 1, batch.Count)

	stored := mustStudyDayPlan(t, planStore, owner, now)
	removedReview := planEntryByID(t, stored, reviewEntry.ID)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, removedReview.RemovedReason)
	assert.True(t, actionAt.Equal(removedReview.RemovedAt), "the mark removes the recognition entry at its action time")
	assert.Equal(t, reviewEntry.Position, removedReview.Position)
	keptProduction := planEntryByID(t, stored, productionEntry.ID)
	require.NotNil(t, keptProduction)
	assert.True(t, keptProduction.Active(), "the active Production entry stays active")
	assert.True(t, shown.ShownAt.Equal(keptProduction.ShownAt), "the shown Production entry keeps its shown state")
	assert.Len(t, planEntriesForLemma(stored), 2, "the mark creates no duplicate entry")
	accepted, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, accepted, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, accepted[0].Disposition)
	requireProductionUnchanged(t, h, owner, rowsBefore, logsBefore)

	require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, batch.ID, actionAt.Add(10*time.Minute)))
	restored := mustStudyDayPlan(t, planStore, owner, now)
	restoredReview := planEntryByID(t, restored, reviewEntry.ID)
	require.NotNil(t, restoredReview)
	assert.True(t, restoredReview.Active(), "Undo restores the recognition entry in place")
	assert.True(t, restoredReview.RemovedAt.IsZero())
	assert.Equal(t, reviewEntry.Position, restoredReview.Position)
	stillProduction := planEntryByID(t, restored, productionEntry.ID)
	require.NotNil(t, stillProduction)
	assert.True(t, stillProduction.Active(), "Undo leaves the Production entry alone")
	assert.True(t, keptProduction.ShownAt.Equal(stillProduction.ShownAt))
	assert.Len(t, planEntriesForLemma(restored), 2)
	unchanged, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, unchanged, "Undo deletes the Marked known row")
	requireProductionUnchanged(t, h, owner, rowsBefore, logsBefore)
}

func studyKnownMarkUnmarkUndoLeavesProductionScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, planStore, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDayPlan(), h.StudyDiscards()
	now := studyReportDay
	word := dueMatureProductionWord(t, h, owner, true)
	rowsBefore, logsBefore := snapshotProduction(t, h, owner)

	markedAt := now.Add(time.Hour)
	marked, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, markedAt)
	require.NoError(t, err)
	require.Equal(t, 1, marked.Count)

	unmarkedAt := now.Add(3 * time.Hour)
	unmarked, err := marks.UnmarkStudyWords(owner, Language, []domain.StudyItem{word.StudyItem}, unmarkedAt)
	require.NoError(t, err)
	require.Equal(t, 1, unmarked.Count)

	plan, err := planStore.EnsureStudyDayPlan(owner, Language, unmarkedAt)
	require.NoError(t, err)
	reviewEntry := planEntryOfKind(t, plan, domain.StudyDayPlanReview)
	productionEntry := planEntryOfKind(t, plan, domain.StudyDayPlanProductionReview)

	undoAt := unmarkedAt.Add(time.Hour)
	require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, unmarked.ID, undoAt))
	restored := mustStudyDayPlan(t, planStore, owner, unmarkedAt)
	removed := planEntryByID(t, restored, reviewEntry.ID)
	require.NotNil(t, removed)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, removed.RemovedReason, "Undo of Unmark removes today's recognition entry")
	assert.True(t, undoAt.Equal(removed.RemovedAt))
	kept := planEntryByID(t, restored, productionEntry.ID)
	require.NotNil(t, kept)
	assert.True(t, kept.Active(), "Undo of Unmark leaves the Production entry active")
	assert.Equal(t, productionEntry.Position, kept.Position)

	reheld, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, reheld, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, reheld[0].Disposition)
	assert.True(t, markedAt.Equal(reheld[0].DiscardedAt), "the mark keeps its original hold start")
	progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, progress, 1)
	assert.True(t, progress[0].Held)
	requireSameMemory(t, word.Memory, progress[0].Memory)
	requireProductionUnchanged(t, h, owner, rowsBefore, logsBefore)
}

func studyKnownMarkDiscardReplacementPlanScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, digests, planStore := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards(), h.StudyDayPlan()
	now := studyReportDay
	word := dueMatureProductionWord(t, h, owner, true)
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	reviewEntry := planEntryOfKind(t, plan, domain.StudyDayPlanReview)
	productionEntry := planEntryOfKind(t, plan, domain.StudyDayPlanProductionReview)
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, plan.ID, productionEntry.ID, now.Add(30*time.Minute)))
	shown := planEntryOfKind(t, mustStudyDayPlan(t, planStore, owner, now), domain.StudyDayPlanProductionReview)
	rowsBefore, logsBefore := snapshotProduction(t, h, owner)

	markedAt := now.Add(time.Hour)
	marked, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, markedAt)
	require.NoError(t, err)
	require.Equal(t, 1, marked.Count)
	rowBefore, err := digests.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, rowBefore, 1)

	discardAt := markedAt.Add(time.Hour)
	discard, err := digests.DiscardStudyItem(owner, domain.StudyDiscardRecord{
		ProgressID: word.ID, MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps, DiscardedAt: discardAt,
	})
	require.NoError(t, err)
	assert.Equal(t, rowBefore[0].ID, discard.ID, "the Discard replaces the Marked known row in place")
	assert.Equal(t, domain.StudyDiscardDiscarded, discard.Disposition)
	assert.True(t, markedAt.Equal(discard.DiscardedAt), "the hold start stays the original Marked known hold start")
	assert.True(t, rowBefore[0].DispositionAt.Equal(discard.ReplacedMarkAt), "the mark's own disposition time is kept for Undo")

	stored := mustStudyDayPlan(t, planStore, owner, now)
	recognition := planEntryByID(t, stored, reviewEntry.ID)
	require.NotNil(t, recognition)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, recognition.RemovedReason, "the mark's recognition tombstone stays")
	removedProduction := planEntryByID(t, stored, productionEntry.ID)
	require.NotNil(t, removedProduction)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, removedProduction.RemovedReason)
	assert.True(t, discardAt.Equal(removedProduction.RemovedAt), "the Discard removes active entries at its own action time, not the older hold start")
	assert.Equal(t, productionEntry.Position, removedProduction.Position)
	assert.Len(t, planEntriesForLemma(stored), 2, "the Discard creates no duplicate entry")
	requireProductionUnchanged(t, h, owner, rowsBefore, logsBefore)

	_, undoable, err := digests.StudyDiscardUndoable(owner, discard.ID)
	require.NoError(t, err)
	require.True(t, undoable)
	undoAt := discardAt.Add(10 * time.Minute)
	require.NoError(t, digests.UndoStudyDiscard(owner, discard.ID, undoAt))

	restoredRows, err := digests.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, restoredRows, 1)
	assert.Equal(t, rowBefore[0].ID, restoredRows[0].ID)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, restoredRows[0].Disposition, "the Discard's Undo restores the Marked known row")
	assert.True(t, markedAt.Equal(restoredRows[0].DiscardedAt), "the original hold start is kept")
	assert.True(t, rowBefore[0].DispositionAt.Equal(restoredRows[0].DispositionAt), "the mark's disposition time is restored")
	restoredPlan := mustStudyDayPlan(t, planStore, owner, now)
	restoredProduction := planEntryByID(t, restoredPlan, productionEntry.ID)
	require.NotNil(t, restoredProduction)
	assert.True(t, restoredProduction.Active(), "the same-day Undo restores the Production entry the Discard removed")
	assert.True(t, restoredProduction.RemovedAt.IsZero())
	assert.Equal(t, productionEntry.Position, restoredProduction.Position, "in its place")
	assert.True(t, shown.ShownAt.Equal(restoredProduction.ShownAt), "keeping its shown state")
	stillRecognition := planEntryByID(t, restoredPlan, reviewEntry.ID)
	require.NotNil(t, stillRecognition)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, stillRecognition.RemovedReason, "the earlier mark's recognition tombstone stays")
	events, err := h.StudyKnownMarkEvents(owner, Language)
	require.NoError(t, err)
	assert.Len(t, events, 1, "Undo of the Discard records no new mark event")
	requireProductionUnchanged(t, h, owner, rowsBefore, logsBefore)
}

func studyKnownMarkDiscardReplacementEarlierTombstoneScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, digests, planStore := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards(), h.StudyDayPlan()
	now := studyReportDay
	word := dueMatureProductionWord(t, h, owner, true)
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	reviewEntry := planEntryOfKind(t, plan, domain.StudyDayPlanReview)
	productionEntry := planEntryOfKind(t, plan, domain.StudyDayPlanProductionReview)

	firstDiscardAt := now.Add(time.Hour)
	firstDiscard, err := digests.DiscardStudyItem(owner, domain.StudyDiscardRecord{
		ProgressID: word.ID, MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps, DiscardedAt: firstDiscardAt,
	})
	require.NoError(t, err)
	require.Equal(t, domain.StudyDiscardDiscarded, firstDiscard.Disposition)

	markAt := firstDiscardAt.Add(time.Hour)
	batch, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, markAt)
	require.NoError(t, err)
	require.Equal(t, 1, batch.Count)

	secondDiscardAt := markAt.Add(time.Hour)
	secondDiscard, err := digests.DiscardStudyItem(owner, domain.StudyDiscardRecord{
		ProgressID: word.ID, MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps, DiscardedAt: secondDiscardAt,
	})
	require.NoError(t, err)
	require.Equal(t, firstDiscard.ID, secondDiscard.ID)
	require.Equal(t, domain.StudyDiscardDiscarded, secondDiscard.Disposition)
	require.True(t, firstDiscardAt.Equal(secondDiscard.DiscardedAt), "the hold start stays the first Discard's")

	require.NoError(t, digests.UndoStudyDiscard(owner, secondDiscard.ID, secondDiscardAt.Add(10*time.Minute)))
	rows, err := digests.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, rows[0].Disposition, "the second Discard's Undo restores the mark")
	today := mustStudyDayPlan(t, planStore, owner, now)
	for _, id := range []string{reviewEntry.ID, productionEntry.ID} {
		entry := planEntryByID(t, today, id)
		require.NotNil(t, entry)
		assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, entry.RemovedReason, "the earlier Discard's tombstone stays removed")
		assert.True(t, firstDiscardAt.Equal(entry.RemovedAt))
	}
	events, err := h.StudyKnownMarkEvents(owner, Language)
	require.NoError(t, err)
	assert.Len(t, events, 1, "the mark event stays and no new mark event is written")
}

func studyKnownMarkReplacesDiscardProductionScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, digests, planStore := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards(), h.StudyDayPlan()
	now := studyReportDay
	word := dueMatureProductionWord(t, h, owner, false)
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	reviewEntry := planEntryOfKind(t, plan, domain.StudyDayPlanReview)
	productionEntry := planEntryOfKind(t, plan, domain.StudyDayPlanFirstProduction)

	discardAt := now.Add(time.Hour)
	discard, err := digests.DiscardStudyItem(owner, domain.StudyDiscardRecord{
		ProgressID: word.ID, MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps, DiscardedAt: discardAt,
	})
	require.NoError(t, err)
	require.Equal(t, domain.StudyDiscardDiscarded, discard.Disposition)
	discardedPlan := mustStudyDayPlan(t, planStore, owner, now)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, planEntryByID(t, discardedPlan, reviewEntry.ID).RemovedReason)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, planEntryByID(t, discardedPlan, productionEntry.ID).RemovedReason)

	markAt := discardAt.Add(time.Hour)
	batch, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, markAt)
	require.NoError(t, err)
	require.Equal(t, 1, batch.Count)
	rows, err := digests.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, discard.ID, rows[0].ID)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, rows[0].Disposition)
	assert.True(t, discardAt.Equal(rows[0].DiscardedAt), "the mark replacing the Discard keeps its original hold start")

	today := mustStudyDayPlan(t, planStore, owner, now)
	for _, entry := range []domain.StudyDayPlanItem{planEntryByID(t, today, reviewEntry.ID), planEntryByID(t, today, productionEntry.ID)} {
		require.NotNil(t, entry)
		assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, entry.RemovedReason, "a removed Production entry stays removed through the mark")
		assert.True(t, discardAt.Equal(entry.RemovedAt))
	}
	assert.Len(t, planEntriesForLemma(today), 2, "no duplicate entry appears")

	nextPlan, err := planStore.EnsureStudyDayPlan(owner, Language, now.AddDate(0, 0, 1))
	require.NoError(t, err)
	nextProduction := planEntryOfKind(t, nextPlan, domain.StudyDayPlanFirstProduction)
	assert.True(t, nextProduction.Active(), "the next plan schedules the eligible Marked known word's first Production attempt")
	assert.False(t, hasReviewEntryForLemma(nextPlan, "haus"), "the recognition review stays omitted while marked")
}

func hasReviewEntryForLemma(plan domain.StudyDayPlan, lemma string) bool {
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanReview && item.Item.CanonicalLemma == lemma {
			return true
		}
	}
	return false
}

// studyKnownMarkReceiptSeeder is the adapter capability the older-receipt
// contract needs: it adds a Production plan-entry ID to an existing mark event's
// saved removed_plan_item_ids, as a receipt written before the recognition-only
// rule could hold.
type studyKnownMarkReceiptSeeder interface {
	SeedStudyKnownMarkRemovedPlanItemID(t *testing.T, owner, batchID string, identity domain.StudyItem, itemID string)
}

func seedStudyKnownMarkRemovedPlanItemID(t *testing.T, h Harness, owner, batchID string, identity domain.StudyItem, itemID string) {
	t.Helper()
	seeder, ok := h.Seeds().(studyKnownMarkReceiptSeeder)
	if !ok {
		t.Fatalf("store adapter %T cannot seed an older mark receipt", h.Seeds())
	}
	seeder.SeedStudyKnownMarkRemovedPlanItemID(t, owner, batchID, identity, itemID)
}

func studyKnownMarkOldReceiptScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, planStore, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDayPlan(), h.StudyDiscards()
	now := studyReportDay
	word := dueMatureProductionWord(t, h, owner, true)
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	reviewEntry := planEntryOfKind(t, plan, domain.StudyDayPlanReview)
	productionEntry := planEntryOfKind(t, plan, domain.StudyDayPlanProductionReview)

	actionAt := now.Add(time.Hour)
	batch, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, actionAt)
	require.NoError(t, err)
	require.Equal(t, 1, batch.Count)

	// An older receipt had removed both entries with marked_known; today's
	// Production entry is already removed and its ID is in the saved receipt.
	require.NoError(t, planStore.RemoveStudyDayPlanItem(owner, plan.ID, productionEntry.ID, domain.StudyDayPlanRemovedMarkedKnown, actionAt))
	seedStudyKnownMarkRemovedPlanItemID(t, h, owner, batch.ID, word.StudyItem, productionEntry.ID)
	beforeUndo := mustStudyDayPlan(t, planStore, owner, now)
	require.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, planEntryByID(t, beforeUndo, productionEntry.ID).RemovedReason)

	require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, batch.ID, actionAt.Add(10*time.Minute)))
	after := mustStudyDayPlan(t, planStore, owner, now)
	recognition := planEntryByID(t, after, reviewEntry.ID)
	require.NotNil(t, recognition)
	assert.True(t, recognition.Active(), "the recognition entry in the receipt is restored")
	production := planEntryByID(t, after, productionEntry.ID)
	require.NotNil(t, production)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, production.RemovedReason, "an older receipt never reopens a Production entry")
	assert.True(t, actionAt.Equal(production.RemovedAt), "the removed Production entry keeps its removal time")
	stored, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, stored, "the Undo deletes the Marked known row")
}

package storecontract

import (
	"sync"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dueReviewProgress makes the given ready words due reviews for the Study day
// at now: it takes them into study and grades them Got it into a review due an
// hour ago, last answered two days ago, so PlanStudyDayReviews admits them.
func dueReviewProgress(t *testing.T, h Harness, owner string, now time.Time, lemmas ...string) []domain.StudyProgress {
	t.Helper()
	for _, lemma := range lemmas {
		identity := studyNoun(lemma)
		materialID := readyStudyWord(t, h.Study(), owner, identity)
		seedIntroducedStudyWord(t, h, owner, identity, materialID, now)
	}
	progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	for _, word := range progress {
		after := domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.Add(-time.Hour), Stability: 3, Difficulty: 5,
			ScheduledDays: 1, Reps: 1, LastReview: now.Add(-48 * time.Hour),
		}
		require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
			ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
			ReviewedAt: now.Add(-48 * time.Hour), StudyDay: domain.StudyDay(now), After: after,
		}))
	}
	progress, err = h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	return progress
}

func studyDayPlanScenarios() []Scenario {
	return []Scenario{
		{Name: "a daily plan is made idempotently, kept empty when nothing is due, and read in position order", Run: studyDayPlanMakeScenario},
		{Name: "a daily plan answer completes its entry on Got it, counts Again without completing it, and counts each committed answer once", Run: studyDayPlanCompletionScenario},
		{Name: "a plan answer records nothing for an unknown, another word's, corrected or reported material, while one naming the same word's refreshed material counts", Run: studyDayPlanStaleMaterialAnswerScenario},
		{Name: "plan entries leave for their reason, and a same-day Discard undo restores one in its place", Run: studyDayPlanRemovalScenario},
		{Name: "a §7 removal and a same-day undo re-spread the active unshown entries without moving reviews or history", Run: studyDayPlanRemovalRespreadScenario},
		{Name: "a Discard undone on the next Study day leaves the old plan unchanged", Run: studyDayPlanNextDayUndoScenario},
		{Name: "an Unsuitable-context report on a Review context removes the plan entry without replacing material", Run: studyDayPlanReviewContextReportScenario},
		{Name: "a daily plan holds ready new words up to the setting, spread with reviews, and none at zero or under a fresh Maintaining or Paused plan", Run: studyDayPlanNewWordsScenario},
		{Name: "a planned new word is presented once, keeps its progress and material on a repeat, and completes on Got it", Run: studyDayPlanNewWordAnswerScenario},
		{Name: "a daily plan that has never held an entry is filled once when ready words reach New words a day or no material is being prepared", Run: studyDayPlanFirstFillOnceScenario},
		{Name: "a first plan with only new words waits for a full ready batch or settled preparation instead of locking in a partial batch", Run: studyDayPlanFirstCreationPartialReadyScenario},
		{Name: "a first plan with a due review commits its ready new words without waiting for preparing material", Run: studyDayPlanFirstCreationWithReviewScenario},
		{Name: "a setting or status change does not fill a never-held plan, and a later ensure fills it with the live values", Run: studyDayPlanNeverHeldPlanUsesLiveSettingScenario},
		{Name: "orphaned pending material whose Corpus source is gone does not stop a partial first fill", Run: studyDayPlanOrphanedPendingMaterialScenario},
		{Name: "a daily plan that holds an entry never grows, swaps a stale unshown new word in place after it starts, and leaves a stale entry with no candidate unshown", Run: studyDayPlanStaleSwapScenario},
		{Name: "a daily plan that holds an entry never grows, and raising the setting never replaces a new word removed for a §7 reason", Run: studyDayPlanFixedAfterRemovalScenario},
		{Name: "a Production exclude leaves today's plan entry ineligible, a same-day undo restores it, and fresh include, other reasons, a lapse and a later day leave guards intact", Run: studyDayPlanProductionIneligibleScenario},
		{Name: "lowering New words a day removes unshown new words from the end, while raising or saving the same setting changes nothing and restores nothing", Run: studyDayPlanSettingRecomputeScenario},
		{Name: "a same or raised setting save removes no card restored by a Marked known Undo after a lowering", Run: studyDayPlanSettingMarkedKnownUndoScenario},
		{Name: "raising New words a day after a status cycle adds nothing to a plan that holds entries", Run: studyDayPlanSettingRaisesAfterStatusCycleScenario},
		{Name: "legacy setting tombstones survive same, lower and raised setting saves and the fixed plan never fills them", Run: studyDayPlanSettingTombstonesSurviveScenario},
		{Name: "a Study status change records the status and only removes unshown entries today, preserving setting", Run: studyDayPlanStatusReplanScenario},
		{Name: "the standalone Study status setter removes unshown new words and Production entries on a mixed plan and leaves missing or empty plans untouched", Run: studyDayPlanStandaloneStatusSetterScenario},
		{Name: "the forecast reads recognition and Production reviews due on the next Study day under status, choice and eligibility", Run: studyDayPlanForecastScenario},
		{Name: "the forecast counts a due Production review with no choice only when its frequency is in the Production band", Run: studyDayPlanForecastNoChoiceBandScenario},
		{Name: "a daily plan holds the Production cards its words' choices, frequency and usable sentences allow", Run: studyDayPlanProductionScenario},
		{Name: "a ready new-word material on a Separable particle is not planned while an Eligible occurrence exists", Run: studyDayPlanParticleMaterialNotPlannedScenario},
		{Name: "a planned new word whose material's occurrence becomes a Separable particle is not presented", Run: studyDayPlanParticleMaterialNotPresentedScenario},
		{Name: "a daily plan never offers a held, Discarded, withdrawn, re-introducing or in-study word as new", Run: studyDayPlanBlockedNewWordsScenario},
	}
}

// planEntry finds the plan's entry for a lemma.
func planEntry(t *testing.T, plan domain.StudyDayPlan, lemma string) domain.StudyDayPlanItem {
	t.Helper()
	for _, item := range plan.Items {
		if item.Item.CanonicalLemma == lemma {
			return item
		}
	}
	t.Fatalf("plan has no entry for %s", lemma)
	return domain.StudyDayPlanItem{}
}

func studyDayPlanRemovalScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	actionAt := now.Add(time.Hour)
	progress := dueReviewProgress(t, h, owner, now, "discard", "held", "reintroduced", "stay", "unprepared", "withdrawn")
	byLemma := map[string]domain.StudyProgress{}
	for _, word := range progress {
		byLemma[word.CanonicalLemma] = word
	}
	planStore := h.StudyDayPlan()
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 6)
	positions := map[string]int64{}
	for _, item := range plan.Items {
		positions[item.Item.CanonicalLemma] = item.Position
	}

	// Discard removes the entry in the discard's transaction; a same-day Undo
	// clears the removal and keeps its place.
	discard, err := h.StudyDiscards().DiscardStudyItem(owner, discardRecord(byLemma["discard"]))
	require.NoError(t, err)
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	removed := planEntry(t, stored, "discard")
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, removed.RemovedReason)
	assert.True(t, discard.DiscardedAt.Equal(removed.RemovedAt))
	assert.Equal(t, positions["discard"], removed.Position)
	assert.Equal(t, 5, stored.Remaining())
	require.NoError(t, h.StudyDiscards().UndoStudyDiscard(owner, discard.ID, actionAt.Add(time.Minute)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	restored := planEntry(t, stored, "discard")
	assert.True(t, restored.RemovedAt.IsZero())
	assert.Empty(t, restored.RemovedReason)
	assert.True(t, restored.Active())
	assert.Equal(t, positions["discard"], restored.Position, "the restored entry keeps its place")
	assert.Equal(t, 6, stored.Remaining())

	// A Wrong-word report holds the entry; a repeat of the report does not
	// re-remove it or move its removal time.
	heldReport, err := h.StudyReports().CreateStudyReport(owner, reportRecord(byLemma["held"], domain.StudyReportWrongWord, "wrong word"))
	require.NoError(t, err)
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	held := planEntry(t, stored, "held")
	assert.Equal(t, domain.StudyDayPlanRemovedHeld, held.RemovedReason)
	assert.True(t, heldReport.CreatedAt.Equal(held.RemovedAt))
	laterReport := reportRecord(byLemma["held"], domain.StudyReportWrongWord, "again")
	laterReport.CreatedAt = actionAt.Add(time.Hour)
	repeat, err := h.StudyReports().CreateStudyReport(owner, laterReport)
	require.NoError(t, err)
	assert.Equal(t, heldReport.ID, repeat.ID)
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	heldAgain := planEntry(t, stored, "held")
	assert.Equal(t, domain.StudyDayPlanRemovedHeld, heldAgain.RemovedReason)
	assert.True(t, held.RemovedAt.Equal(heldAgain.RemovedAt), "a repeated report leaves the removal as first written")

	// An Unsuitable-context report on the introducing material sends the entry
	// to re-introduction.
	report, err := h.StudyReports().CreateStudyReport(owner, reportRecord(byLemma["reintroduced"], domain.StudyReportUnsuitableContext, "bad sentence"))
	require.NoError(t, err)
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	reintroduced := planEntry(t, stored, "reintroduced")
	assert.Equal(t, domain.StudyDayPlanRemovedReintroduced, reintroduced.RemovedReason)
	assert.True(t, report.CreatedAt.Equal(reintroduced.RemovedAt))

	// A correction withdrawal removes the entry too.
	require.NoError(t, h.StudyCorrections().SetStudyWordWithdrawn(owner, byLemma["withdrawn"].ID, true, actionAt))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	withdrawn := planEntry(t, stored, "withdrawn")
	assert.Equal(t, domain.StudyDayPlanRemovedWithdrawn, withdrawn.RemovedReason)
	assert.True(t, actionAt.Equal(withdrawn.RemovedAt))

	// An unpreparable re-introduction's withdrawal also removes the entry in
	// the same transaction.
	prep := byLemma["unprepared"]
	require.NoError(t, h.StudyCorrections().SupersedeStudyMaterial(owner, prep.MaterialID))
	replacement, created, err := h.Study().ReserveStudyMaterial(owner, prep.StudyItem)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialUnpreparable(owner, replacement, domain.StudyOmissionSentenceQuality))
	require.NoError(t, h.StudyCorrections().CompleteStudyReintroductions(owner, Language, actionAt))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	unprepared := planEntry(t, stored, "unprepared")
	assert.Equal(t, domain.StudyDayPlanRemovedWithdrawn, unprepared.RemovedReason)
	assert.True(t, actionAt.Equal(unprepared.RemovedAt))

	// Removed entries do not count and nothing replaces them; the untouched
	// entry and the restored Discard still count.
	assert.Equal(t, 2, stored.Remaining())
	assert.False(t, stored.Finished())
	assert.True(t, planEntry(t, stored, "stay").Active())
	assert.True(t, planEntry(t, stored, "discard").Active())
	for _, item := range stored.Items {
		assert.Equal(t, positions[item.Item.CanonicalLemma], item.Position, "no removal moves another entry")
	}

	// A withdrawn word returning does not restore its removed entry.
	require.NoError(t, h.StudyCorrections().SetStudyWordWithdrawn(owner, byLemma["withdrawn"].ID, false, actionAt.Add(time.Minute)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	returned := planEntry(t, stored, "withdrawn")
	assert.Equal(t, domain.StudyDayPlanRemovedWithdrawn, returned.RemovedReason)
	assert.True(t, actionAt.Equal(returned.RemovedAt))
	assert.Equal(t, 2, stored.Remaining())
}

func studyDayPlanStaleMaterialAnswerScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	progress := dueReviewProgress(t, h, owner, now, "haus", "buch", "weg")
	require.Len(t, progress, 3)
	byLemma := map[string]domain.StudyProgress{}
	for _, item := range progress {
		byLemma[item.CanonicalLemma] = item
	}
	word, other, reported := byLemma["haus"], byLemma["buch"], byLemma["weg"]
	planStore, progressStore, corrections := h.StudyDayPlan(), h.StudyProgress(), h.StudyCorrections()
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 3)
	item := planEntry(t, plan, "haus")
	logsBefore, err := progressStore.ListStudyReviewLog(owner, word.ID)
	require.NoError(t, err)
	after := domain.StudyMemory{
		State: domain.StudyStateReview, Due: domain.NextStudyDayStart(now), Stability: 3, Difficulty: 5,
		ScheduledDays: 1, Reps: word.Memory.Reps + 1, LastReview: now,
	}
	stale := domain.StudyGradeRecord{
		ProgressID: word.ID, ExpectedReps: word.Memory.Reps, MaterialID: "00000000-0000-4000-8000-0000000000aa",
		Grade: domain.StudyGradeGotIt, ReviewedAt: now, StudyDay: "2026-11-25", After: after,
		PlanID: plan.ID, PlanItemID: item.ID, PlanItemKind: item.Kind,
	}
	require.ErrorIs(t, progressStore.RecordStudyGrade(owner, stale), domain.ErrStudyStale)
	anotherWord := stale
	anotherWord.MaterialID = other.MaterialID
	require.ErrorIs(t, progressStore.RecordStudyGrade(owner, anotherWord), domain.ErrStudyStale)
	logsAfter, err := progressStore.ListStudyReviewLog(owner, word.ID)
	require.NoError(t, err)
	assert.Len(t, logsAfter, len(logsBefore), "an unknown or another word's material writes no log")
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 0, stored.AnswerCount, "an unknown or another word's material counts no answer")
	assert.True(t, planEntryByID(t, stored, item.ID).Active(), "an unknown or another word's material completes nothing")

	// A real refresh moves the word onto refreshed material of the same word:
	// the answer naming the earlier material the card showed counts and logs
	// that material.
	shownMaterial := word.MaterialID
	ref := newWordCandidateRef(t, h, owner, word.StudyItem)
	refresh, created, err := corrections.ReserveStudyRefresh(owner, word.StudyItem, shownMaterial, ref)
	require.NoError(t, err)
	require.True(t, created)
	content := studyReadyContent()
	content.BookID, content.AnalysisRunID, content.CorpusID = ref.BookID, ref.AnalysisRunID, ref.CorpusID
	content.SentenceOrdinal, content.TokenOrdinal = ref.SentenceOrdinal, ref.TokenOrdinal
	content.TargetWord, content.Gloss = word.CanonicalLemma, "a home"
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, refresh, content))
	require.NoError(t, corrections.CompleteStudyRefreshes(owner, Language, now))
	listed, err := progressStore.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	var moved domain.StudyProgress
	for _, item := range listed {
		if item.ID == word.ID {
			moved = item
		}
	}
	require.NotEqual(t, shownMaterial, moved.MaterialID, "the word moved onto refreshed material before the answer")
	require.False(t, moved.Corrected(), "a refresh is not a correction")
	refreshed := stale
	refreshed.MaterialID = shownMaterial
	require.NoError(t, progressStore.RecordStudyGrade(owner, refreshed))
	logsAfter, err = progressStore.ListStudyReviewLog(owner, word.ID)
	require.NoError(t, err)
	require.Len(t, logsAfter, len(logsBefore)+1, "the same-word refreshed material grades once")
	assert.Equal(t, shownMaterial, logsAfter[len(logsAfter)-1].MaterialID, "the review log names the material shown")
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 1, stored.AnswerCount, "the same-word refreshed material grades and counts")
	assert.False(t, planEntryByID(t, stored, item.ID).Active())
	assert.True(t, planEntry(t, stored, "buch").Active(), "the other word's entry is untouched")
	assert.True(t, planEntry(t, stored, "weg").Active(), "the reported word's entry is untouched until its report")

	// A correction replaces a word's material and marks it corrected: an
	// answer naming the old material is refused even while its plan entry is
	// active, and also across the next Study day.
	otherEntry := planEntry(t, stored, "buch")
	otherLogsBefore, err := progressStore.ListStudyReviewLog(owner, other.ID)
	require.NoError(t, err)
	otherAfter := after
	otherAfter.Reps = other.Memory.Reps + 1
	require.NoError(t, corrections.SupersedeStudyMaterial(owner, other.MaterialID))
	replacement, created, err := h.Study().ReserveStudyMaterial(owner, other.StudyItem)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, replacement, studyReadyContent()))
	require.NoError(t, corrections.CompleteStudyReintroductions(owner, Language, now.Add(time.Hour)))
	corrected := domain.StudyGradeRecord{
		ProgressID: other.ID, ExpectedReps: other.Memory.Reps, MaterialID: other.MaterialID,
		Grade: domain.StudyGradeGotIt, ReviewedAt: now.Add(2 * time.Hour), StudyDay: "2026-11-25", After: otherAfter,
		PlanID: plan.ID, PlanItemID: otherEntry.ID, PlanItemKind: otherEntry.Kind,
	}
	require.ErrorIs(t, progressStore.RecordStudyGrade(owner, corrected), domain.ErrStudyStale, "a corrected word's old material is refused")
	acrossDay := corrected
	acrossDay.PlanID, acrossDay.PlanItemID, acrossDay.PlanItemKind = "", "", ""
	acrossDay.ReviewedAt, acrossDay.StudyDay = now.Add(24*time.Hour), "2026-11-26"
	require.ErrorIs(t, progressStore.RecordStudyGrade(owner, acrossDay), domain.ErrStudyStale, "a corrected word's old material stays refused across the Study day")
	otherLogsAfter, err := progressStore.ListStudyReviewLog(owner, other.ID)
	require.NoError(t, err)
	assert.Len(t, otherLogsAfter, len(otherLogsBefore), "a corrected word's old material writes no log")
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 1, stored.AnswerCount, "a corrected word's old material counts no answer")
	assert.True(t, planEntryByID(t, stored, otherEntry.ID).Active(), "a corrected word's old material completes nothing")

	// An Unsuitable-context report replaces the material the same way: an
	// answer naming the old material is refused after the replacement completes
	// and across the next Study day.
	reportedLogsBefore, err := progressStore.ListStudyReviewLog(owner, reported.ID)
	require.NoError(t, err)
	_, err = h.StudyReports().CreateStudyReport(owner, reportRecord(reported, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	replacement, created, err = h.Study().ReserveStudyMaterial(owner, reported.StudyItem)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, replacement, studyReadyContent()))
	require.NoError(t, corrections.CompleteStudyReintroductions(owner, Language, now.Add(2*time.Hour)))
	reportedAfter := after
	reportedAfter.Reps = reported.Memory.Reps + 1
	reportedRecord := domain.StudyGradeRecord{
		ProgressID: reported.ID, ExpectedReps: reported.Memory.Reps, MaterialID: reported.MaterialID,
		Grade: domain.StudyGradeGotIt, ReviewedAt: now.Add(3 * time.Hour), StudyDay: "2026-11-25", After: reportedAfter,
	}
	require.ErrorIs(t, progressStore.RecordStudyGrade(owner, reportedRecord), domain.ErrStudyStale, "a reported word's old material is refused")
	acrossReportDay := reportedRecord
	acrossReportDay.ReviewedAt, acrossReportDay.StudyDay = now.Add(24*time.Hour), "2026-11-26"
	require.ErrorIs(t, progressStore.RecordStudyGrade(owner, acrossReportDay), domain.ErrStudyStale, "a reported word's old material stays refused across the Study day")
	reportedLogsAfter, err := progressStore.ListStudyReviewLog(owner, reported.ID)
	require.NoError(t, err)
	assert.Len(t, reportedLogsAfter, len(reportedLogsBefore), "a reported word's old material writes no log")
}

func studyDayPlanRemovalRespreadScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	actionAt := now.Add(time.Hour)
	progress := dueReviewProgress(t, h, owner, now, "reva", "revb", "revc")
	byLemma := map[string]domain.StudyProgress{}
	for _, word := range progress {
		byLemma[word.CanonicalLemma] = word
	}
	for _, lemma := range []string{"haus", "buch", "tisch"} {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	planStore := h.StudyDayPlan()
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 6)
	var reviews, newWords []domain.StudyDayPlanItem
	before := map[string]int64{}
	for _, item := range plan.Items {
		before[item.ID] = item.Position
		switch item.Kind {
		case domain.StudyDayPlanReview:
			reviews = append(reviews, item)
		case domain.StudyDayPlanNewWord:
			newWords = append(newWords, item)
		case domain.StudyDayPlanProductionReview, domain.StudyDayPlanFirstProduction:
		}
	}
	require.Len(t, reviews, 3)
	require.Len(t, newWords, 3)

	// A Wrong-word report removes a review entry and re-spreads the active
	// unshown new words around the remaining reviews.
	_, err = h.StudyReports().CreateStudyReport(owner, reportRecord(byLemma[reviews[0].Item.CanonicalLemma], domain.StudyReportWrongWord, "wrong"))
	require.NoError(t, err)
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	removedReview := planEntryByID(t, stored, reviews[0].ID)
	assert.Equal(t, domain.StudyDayPlanRemovedHeld, removedReview.RemovedReason)
	assert.Equal(t, before[reviews[0].ID], removedReview.Position, "the removed entry keeps its position")
	for _, review := range reviews[1:] {
		assert.Equal(t, before[review.ID], planEntryByID(t, stored, review.ID).Position, "reviews never move")
	}
	moved := false
	afterReport := map[string]int64{}
	for _, newWord := range newWords {
		entry := planEntryByID(t, stored, newWord.ID)
		assert.True(t, entry.Active())
		afterReport[newWord.ID] = entry.Position
		if entry.Position != before[newWord.ID] {
			moved = true
		}
	}
	assert.True(t, moved, "a §7 removal re-spreads the active unshown entries")

	// A Discard of a second review re-spreads again; undoing it same day
	// restores the spread it had before.
	discard, err := h.StudyDiscards().DiscardStudyItem(owner, discardRecord(byLemma[reviews[1].Item.CanonicalLemma]))
	require.NoError(t, err)
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, planEntryByID(t, stored, reviews[1].ID).RemovedReason)
	moved = false
	for _, newWord := range newWords {
		if planEntryByID(t, stored, newWord.ID).Position != afterReport[newWord.ID] {
			moved = true
		}
	}
	assert.True(t, moved, "a second §7 removal re-spreads the active unshown entries again")
	require.NoError(t, h.StudyDiscards().UndoStudyDiscard(owner, discard.ID, actionAt.Add(time.Minute)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Empty(t, planEntryByID(t, stored, reviews[1].ID).RemovedReason)
	for _, newWord := range newWords {
		assert.Equal(t, afterReport[newWord.ID], planEntryByID(t, stored, newWord.ID).Position, "a same-day undo re-spreads the restored state")
	}
}

func studyDayPlanFixedAfterRemovalScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	planStore, settings := h.StudyDayPlan(), h.StudyLanguageSettings()
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 5, now))
	lemmas := []string{"haus", "buch", "tisch", "kind", "wasser"}
	for _, lemma := range lemmas {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	newWords := planNewWordEntries(plan)
	require.Len(t, newWords, 5)
	removedEntry := newWords[2]
	removeAt := now.Add(time.Minute)
	require.NoError(t, planStore.RemoveStudyDayPlanItem(owner, plan.ID, removedEntry.ID, domain.StudyDayPlanRemovedDiscarded, removeAt))

	// More material becomes ready, and raising the setting adds nothing to a
	// plan that already holds an entry. The §7 removal keeps its setting slot.
	afterRemoval, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	readyNewWordCandidate(t, h, owner, studyNoun("zeit"))
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 10, now.Add(2*time.Minute)))
	raised, err := planStore.EnsureStudyDayPlan(owner, Language, now.Add(3*time.Minute))
	require.NoError(t, err)
	assert.Len(t, planNewWordEntries(raised), 5, "a plan holding an entry never grows")
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, planEntryByID(t, raised, removedEntry.ID).RemovedReason)
	assert.Equal(t, 4, planActiveNewWordCount(raised))
	assert.Equal(t, afterRemoval.Items, raised.Items)
}

func studyDayPlanReviewContextReportScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	seedReviewBook(t, h)
	progress := dueReviewProgress(t, h, owner, now, "weg")
	require.Len(t, progress, 1)
	word := progress[0]
	planStore := h.StudyDayPlan()
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 1)

	occurrences, err := h.StudyCorrections().ListStudyOccurrences(owner, word.StudyItem)
	require.NoError(t, err)
	require.NotEmpty(t, occurrences)
	require.NoError(t, h.StudyProgress().RecordStudyReviewContext(owner, reviewContextRecord(t, h, owner, word, occurrences[0])))
	contexts := storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 1)

	report := reportRecord(word, domain.StudyReportUnsuitableContext, "bad context")
	report.ContextKind, report.ReviewContextID = domain.ReviewContextReview, contexts[0].ID
	created, err := h.StudyReports().CreateStudyReport(owner, report)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportUnsuitableContext, created.Kind)

	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	entry := planEntry(t, stored, "weg")
	assert.False(t, entry.Active(), "the reported day's card leaves the plan")
	assert.Equal(t, domain.StudyDayPlanRemovedReintroduced, entry.RemovedReason)
	assert.Equal(t, 0, stored.Remaining(), "the suppressed entry no longer strands N left")
	assert.True(t, stored.Finished())
	progressAfter, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, progressAfter, 1)
	assert.Equal(t, word.MaterialID, progressAfter[0].MaterialID, "the Study material is unaffected")
	assert.False(t, progressAfter[0].Reintroducing, "a Review-context report re-introduces nothing")
}

func studyDayPlanNextDayUndoScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	progress := dueReviewProgress(t, h, owner, now, "haus", "buch")
	var haus domain.StudyProgress
	for _, word := range progress {
		if word.CanonicalLemma == "haus" {
			haus = word
		}
	}
	require.NotEmpty(t, haus.ID)
	planStore := h.StudyDayPlan()
	_, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	discard, err := h.StudyDiscards().DiscardStudyItem(owner, discardRecord(haus))
	require.NoError(t, err)

	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	removed := planEntry(t, stored, "haus")
	require.Equal(t, domain.StudyDayPlanRemovedDiscarded, removed.RemovedReason)

	// Undo on the next Study day lifts the discard but leaves yesterday's plan
	// as it stands.
	require.NoError(t, h.StudyDiscards().UndoStudyDiscard(owner, discard.ID, now.Add(24*time.Hour)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	stillRemoved := planEntry(t, stored, "haus")
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, stillRemoved.RemovedReason)
	assert.True(t, discard.DiscardedAt.Equal(stillRemoved.RemovedAt), "yesterday's plan is untouched")
	assert.Equal(t, 1, stored.Remaining())
	discards, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, discards, "the Undo itself lifts the discard")
}

func studyDayPlanMakeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	progress := dueReviewProgress(t, h, owner, now, "haus", "buch")
	planStore := h.StudyDayPlan()

	type made struct {
		plan domain.StudyDayPlan
		err  error
	}
	results := make(chan made, 4)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
			results <- made{plan, err}
		})
	}
	wg.Wait()
	close(results)
	var plans []domain.StudyDayPlan
	for result := range results {
		require.NoError(t, result.err)
		plans = append(plans, result.plan)
	}
	require.Len(t, plans, 4)
	first := plans[0]
	for _, plan := range plans {
		assert.Equal(t, first.ID, plan.ID, "concurrent makes return the one plan")
		assert.Equal(t, "2026-11-25", plan.StudyDay)
		assert.Equal(t, Language, plan.Language)
		assert.True(t, now.Equal(plan.CreatedAt))
	}
	require.Len(t, first.Items, 2)
	assert.Equal(t, []string{"buch", "haus"}, []string{first.Items[0].Item.CanonicalLemma, first.Items[1].Item.CanonicalLemma}, "due order; ties break on identity")
	assert.Equal(t, []int64{0, int64(1) << 32}, []int64{first.Items[0].Position, first.Items[1].Position}, "positions are sparse from creation")
	for _, item := range first.Items {
		assert.Equal(t, first.ID, item.PlanID)
		assert.Equal(t, domain.StudyDayPlanReview, item.Kind)
		assert.Equal(t, Language, item.Item.Language)
		assert.True(t, item.ShownAt.IsZero())
		assert.True(t, item.CompletedAt.IsZero())
		assert.True(t, item.RemovedAt.IsZero())
		assert.Empty(t, item.RemovedReason)
		assert.Nil(t, item.ReturnsAfter)
	}

	read, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, first, read)
	_, err = planStore.GetStudyDayPlan(h.Seeds().OtherOwner(), Language, "2026-11-25")
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = planStore.GetStudyDayPlan(owner, "it", "2026-11-25")
	require.ErrorIs(t, err, domain.ErrNotFound)
	counts, err := planStore.CountIncompleteStudyDayPlanItemsByLanguage(owner, now)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{Language: 2}, counts, "every incomplete entry of the day's plan counts, in one grouped read")
	otherCounts, err := planStore.CountIncompleteStudyDayPlanItemsByLanguage(h.Seeds().OtherOwner(), now)
	require.NoError(t, err)
	assert.Empty(t, otherCounts, "another learner's plans never count")

	// An empty plan is kept: nothing due still makes one plan, and a second
	// call returns it unchanged with no entries.
	empty, err := planStore.EnsureStudyDayPlan(owner, "it", now)
	require.NoError(t, err)
	assert.Empty(t, empty.Items)
	again, err := planStore.EnsureStudyDayPlan(owner, "it", now)
	require.NoError(t, err)
	assert.Equal(t, empty.ID, again.ID)
	assert.Empty(t, again.Items)
	counts, err = planStore.CountIncompleteStudyDayPlanItemsByLanguage(owner, now)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{Language: 2}, counts, "an empty plan leaves its language out")
	nextDayCounts, err := planStore.CountIncompleteStudyDayPlanItemsByLanguage(owner, now.AddDate(0, 0, 1))
	require.NoError(t, err)
	assert.Empty(t, nextDayCounts, "another Study day's plans never count")

	// start and show are idempotent, and a later call moves neither mark.
	startAt := now.Add(10 * time.Minute)
	require.NoError(t, planStore.StartStudyDayPlan(owner, first.ID, startAt))
	require.NoError(t, planStore.StartStudyDayPlan(owner, first.ID, startAt.Add(time.Hour)))
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, first.ID, first.Items[0].ID, startAt))
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, first.ID, first.Items[0].ID, startAt.Add(time.Hour)))
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.True(t, startAt.Equal(stored.StartedAt))
	assert.True(t, startAt.Equal(stored.Items[0].ShownAt))
	assert.True(t, stored.Items[1].ShownAt.IsZero(), "only the served entry is marked")

	byLemma := map[string]domain.StudyProgress{}
	for _, word := range progress {
		byLemma[word.CanonicalLemma] = word
	}
	require.Len(t, byLemma, 2)
}

func studyDayPlanCompletionScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	progress := dueReviewProgress(t, h, owner, now, "haus", "buch")
	byLemma := map[string]domain.StudyProgress{}
	for _, word := range progress {
		byLemma[word.CanonicalLemma] = word
	}
	planStore, progressStore := h.StudyDayPlan(), h.StudyProgress()
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 2)
	gotIt, again := plan.Items[0], plan.Items[1]

	reviewAfter := domain.StudyMemory{
		State: domain.StudyStateReview, Due: domain.NextStudyDayStart(now), Stability: 3, Difficulty: 5,
		ScheduledDays: 1, Reps: 2, LastReview: now,
	}
	gotItWord := byLemma[gotIt.Item.CanonicalLemma]
	require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: gotItWord.ID, ExpectedReps: gotItWord.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now, StudyDay: domain.StudyDay(now), After: reviewAfter,
		PlanID: plan.ID, PlanItemID: gotIt.ID, PlanItemKind: gotIt.Kind,
	}))
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.True(t, now.Equal(stored.Items[0].CompletedAt), "Got it completes the entry")
	assert.Equal(t, 1, stored.AnswerCount)
	assert.Equal(t, 1, stored.Remaining())
	assert.True(t, stored.Items[1].CompletedAt.IsZero())
	counts, err := planStore.CountIncompleteStudyDayPlanItemsByLanguage(owner, now)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{Language: 1}, counts, "a completed entry leaves the grouped count")

	againAfter := domain.StudyMemory{
		State: domain.StudyStateRelearning, Due: now.Add(time.Minute), Stability: 1, Difficulty: 5,
		ScheduledDays: 1, Reps: 2, Lapses: 1, LastReview: now,
	}
	againWord := byLemma[again.Item.CanonicalLemma]
	againRecord := domain.StudyGradeRecord{
		ProgressID: againWord.ID, ExpectedReps: againWord.Memory.Reps, Grade: domain.StudyGradeAgain,
		ReviewedAt: now, StudyDay: domain.StudyDay(now), After: againAfter,
		PlanID: plan.ID, PlanItemID: again.ID, PlanItemKind: again.Kind,
	}
	require.NoError(t, progressStore.RecordStudyGrade(owner, againRecord))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.True(t, stored.Items[1].CompletedAt.IsZero(), "Again leaves the entry incomplete")
	require.NotNil(t, stored.Items[1].ReturnsAfter)
	assert.Equal(t, 7, *stored.Items[1].ReturnsAfter, "post-increment answer count 2 plus AgainGap 5")
	assert.Equal(t, 2, stored.AnswerCount, "Again counts as an answer")
	assert.Equal(t, 1, stored.Remaining(), "Again is counted once")
	assert.False(t, stored.Finished())
	counts, err = planStore.CountIncompleteStudyDayPlanItemsByLanguage(owner, now)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{Language: 1}, counts, "an Again entry stays in the grouped count")

	// A duplicate/stale post records nothing: neither the log nor the plan's
	// answer count moves.
	beforeLogs, err := progressStore.ListStudyReviewLog(owner, againWord.ID)
	require.NoError(t, err)
	require.ErrorIs(t, progressStore.RecordStudyGrade(owner, againRecord), domain.ErrStudyStale)
	afterLogs, err := progressStore.ListStudyReviewLog(owner, againWord.ID)
	require.NoError(t, err)
	assert.Len(t, afterLogs, len(beforeLogs))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 2, stored.AnswerCount, "a stale answer does not count")
	require.NotNil(t, stored.Items[1].ReturnsAfter)
	assert.Equal(t, 7, *stored.Items[1].ReturnsAfter, "a stale answer does not move the return threshold")

	// The entry stays active for its repeat; Got it completes it.
	progress, err = progressStore.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	var repeatWord domain.StudyProgress
	for _, word := range progress {
		if word.ID == againWord.ID {
			repeatWord = word
		}
	}
	repeatAfter := domain.StudyMemory{
		State: domain.StudyStateReview, Due: domain.NextStudyDayStart(now), Stability: 2, Difficulty: 5,
		ScheduledDays: 1, Reps: 3, Lapses: 1, LastReview: now,
	}
	require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: repeatWord.ID, ExpectedReps: repeatWord.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now.Add(time.Minute), StudyDay: domain.StudyDay(now), After: repeatAfter,
		PlanID: plan.ID, PlanItemID: again.ID, PlanItemKind: again.Kind,
	}))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.True(t, now.Add(time.Minute).Equal(stored.Items[1].CompletedAt))
	assert.Nil(t, stored.Items[1].ReturnsAfter, "completing the entry clears its return threshold")
	assert.Equal(t, 3, stored.AnswerCount)
	assert.True(t, stored.Finished())
	assert.Equal(t, 0, stored.Remaining())
	counts, err = planStore.CountIncompleteStudyDayPlanItemsByLanguage(owner, now.Add(time.Minute))
	require.NoError(t, err)
	assert.Empty(t, counts, "a finished plan is absent from the grouped count")
}

// newWordCandidateRef seeds an analyzed Book with one occurrence of identity
// and returns the occurrence the new-word planner can use.
func newWordCandidateRef(t *testing.T, h Harness, owner string, identity domain.StudyItem) domain.StudyOccurrenceRef {
	t.Helper()
	h.Seeds().SeedBook(t, owner, BookSeed{
		Language: identity.Language,
		Occurrences: []OccurrenceSeed{{
			Surface: identity.CanonicalLemma, Lemma: identity.CanonicalLemma, UPOS: identity.UPOS,
			LexicalDiscriminator: identity.LexicalDiscriminator,
		}},
	})
	refs, err := h.StudyCorrections().ListStudyOccurrences(owner, identity)
	require.NoError(t, err)
	require.NotEmpty(t, refs, "the seeded Book has the candidate's occurrence")
	return refs[0]
}

// readyNewWordContent builds ready material content from ref.
func readyNewWordContent(t *testing.T, h Harness, owner string, identity domain.StudyItem, ref domain.StudyOccurrenceRef) domain.StudyMaterialReadyContent {
	t.Helper()
	sentence, err := h.StudyCorrections().StudyOccurrenceSentence(owner, ref)
	require.NoError(t, err)
	return domain.StudyMaterialReadyContent{
		BookID: ref.BookID, AnalysisRunID: ref.AnalysisRunID, CorpusID: ref.CorpusID,
		SentenceOrdinal: ref.SentenceOrdinal, TokenOrdinal: ref.TokenOrdinal,
		Sentence: sentence.Text, TargetWord: identity.CanonicalLemma,
		Gloss: "the " + identity.CanonicalLemma, SentenceTranslation: "Here stands the word.",
		SentenceTranslationTargets: []string{"word"},
	}
}

// pendingNewWordCandidate seeds an analyzed Book and an unsettled pending
// material for identity, returning the material ID and its occurrence.
func pendingNewWordCandidate(t *testing.T, h Harness, owner string, identity domain.StudyItem) (string, domain.StudyOccurrenceRef) {
	t.Helper()
	ref := newWordCandidateRef(t, h, owner, identity)
	materialID, created, err := h.Study().ReserveStudyMaterial(owner, identity)
	require.NoError(t, err)
	require.True(t, created)
	return materialID, ref
}

// settleNewWordCandidate marks a pending material ready from ref.
func settleNewWordCandidate(t *testing.T, h Harness, owner string, identity domain.StudyItem, materialID string, ref domain.StudyOccurrenceRef) {
	t.Helper()
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, materialID, readyNewWordContent(t, h, owner, identity, ref)))
}

// readyNewWordCandidate seeds an analyzed Book with one occurrence of identity,
// its Read text, and ready Study material from that occurrence, so the new-word
// planner can choose it.
func readyNewWordCandidate(t *testing.T, h Harness, owner string, identity domain.StudyItem) {
	t.Helper()
	ref := newWordCandidateRef(t, h, owner, identity)
	materialID, created, err := h.Study().ReserveStudyMaterial(owner, identity)
	require.NoError(t, err)
	require.True(t, created)
	settleNewWordCandidate(t, h, owner, identity, materialID, ref)
}

// readyNewWordMaterialAt makes the word's current ready material from a seeded
// occurrence, without requiring it to be an Eligible occurrence.
func readyNewWordMaterialAt(t *testing.T, h Harness, owner string, identity domain.StudyItem, occurrence domain.LemmaReviewOccurrence) {
	t.Helper()
	materialID, created, err := h.Study().ReserveStudyMaterial(owner, identity)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, materialID, domain.StudyMaterialReadyContent{
		BookID: occurrence.BookID, AnalysisRunID: occurrence.AnalysisRunID, CorpusID: occurrence.CorpusID,
		SentenceOrdinal: occurrence.SentenceOrdinal, TokenOrdinal: occurrence.TokenOrdinal,
		Sentence: occurrence.SentenceText, TargetWord: occurrence.Surface,
		Gloss: "the " + identity.CanonicalLemma, SentenceTranslation: "Here stands the word.",
		SentenceTranslationTargets: []string{"word"},
	}))
}

// studyDayPlanParticleMaterialNotPlannedScenario holds that Today's plan does
// not offer a ready new word whose material names a Separable particle, even
// while another Eligible occurrence of the word exists.
func studyDayPlanParticleMaterialNotPlannedScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	bookID := h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
		{Surface: "fort", Lemma: "fort", UPOS: "ADV", Dependency: domain.SeparablePrefixDependency},
		{Surface: "fort", Lemma: "fort", UPOS: "ADV", Dependency: "advmod"},
	}})
	occurrences, err := h.LemmaReview().ListLemmaReviewOccurrences(owner, bookID, "fort")
	require.NoError(t, err)
	require.NotEmpty(t, occurrences)
	particle := occurrences[0]
	for _, occurrence := range occurrences {
		if occurrence.SentenceOrdinal == 0 {
			particle = occurrence
			break
		}
	}
	if particle.SentenceOrdinal != 0 {
		particle.Surface, particle.SentenceText, particle.SentenceOrdinal, particle.TokenOrdinal = "fort", "fort", 0, 0
	}
	identity := studyWord(Language, "fort", "ADV")
	eligible, err := h.StudyCorrections().ListStudyOccurrences(owner, identity)
	require.NoError(t, err)
	require.Len(t, eligible, 1, "another Eligible occurrence of the word exists")
	readyNewWordMaterialAt(t, h, owner, identity, particle)

	plan, err := h.StudyDayPlan().EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	for _, item := range plan.Items {
		assert.NotEqual(t, "fort", item.Item.CanonicalLemma, "a new word whose ready material names a Separable particle is not planned")
	}
	current, err := h.Study().ListCurrentStudyMaterial(owner, Language)
	require.NoError(t, err)
	require.Len(t, current, 1, "the unplanned material stays current for preparation")
	assert.Equal(t, domain.StudyMaterialReady, current[0].State)
}

// studyDayPlanParticleMaterialNotPresentedScenario holds that first
// presentation refuses a planned new word whose material's occurrence the
// current analysis tags a Separable particle, leaving the entry unshown and the
// word unintroduced.
func studyDayPlanParticleMaterialNotPresentedScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	bookID := h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
		{Surface: "fort", Lemma: "fort", UPOS: "ADV", Dependency: "advmod"},
		{Surface: "fort", Lemma: "fort", UPOS: "ADV", Dependency: "advmod"},
	}})
	occurrences, err := h.LemmaReview().ListLemmaReviewOccurrences(owner, bookID, "fort")
	require.NoError(t, err)
	require.Len(t, occurrences, 2)
	identity := studyWord(Language, "fort", "ADV")
	readyNewWordMaterialAt(t, h, owner, identity, occurrences[0])

	planStore := h.StudyDayPlan()
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 1)
	entry := plan.Items[0]
	require.Equal(t, domain.StudyDayPlanNewWord, entry.Kind)

	// A later analysis keeps the occurrence's locator, sentence, lemma and UPOS
	// but tags it a Separable particle; another Eligible occurrence remains.
	h.Seeds().SeedStudySentenceChange(t, owner, bookID, occurrences[0].SentenceOrdinal, occurrences[0].SentenceText, domain.SeparablePrefixDependency)
	_, err = planStore.PresentStudyDayPlanNewWord(owner, plan.ID, entry.ID, now.Add(time.Minute))
	require.ErrorIs(t, err, domain.ErrNotFound, "the material is not presented before preparation replaces it")
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	require.Len(t, stored.Items, 1)
	assert.True(t, stored.Items[0].ShownAt.IsZero(), "the refused entry stays unshown")
	progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, progress, "refusing presentation introduces no word")
	current, err := h.Study().ListCurrentStudyMaterial(owner, Language)
	require.NoError(t, err)
	require.Len(t, current, 1, "the refused material stays current for preparation")
	assert.Equal(t, domain.StudyMaterialReady, current[0].State)
}

func studyDayPlanNewWordsScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	haus, buch := studyNoun("haus"), studyNoun("buch")
	h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
		{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
		{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
	}})
	h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{{Surface: "Buch", Lemma: "buch", UPOS: "NOUN"}}})
	dueReviewProgress(t, h, owner, now, "weg")
	for _, identity := range []domain.StudyItem{haus, buch} {
		refs, err := h.StudyCorrections().ListStudyOccurrences(owner, identity)
		require.NoError(t, err)
		require.NotEmpty(t, refs)
		ref := refs[0]
		sentence, err := h.StudyCorrections().StudyOccurrenceSentence(owner, ref)
		require.NoError(t, err)
		materialID, created, err := h.Study().ReserveStudyMaterial(owner, identity)
		require.NoError(t, err)
		require.True(t, created)
		require.NoError(t, h.Study().RecordStudyMaterialReady(owner, materialID, domain.StudyMaterialReadyContent{
			BookID: ref.BookID, AnalysisRunID: ref.AnalysisRunID, CorpusID: ref.CorpusID,
			SentenceOrdinal: ref.SentenceOrdinal, TokenOrdinal: ref.TokenOrdinal,
			Sentence: sentence.Text, TargetWord: identity.CanonicalLemma,
			Gloss: "the " + identity.CanonicalLemma, SentenceTranslation: "Here stands the word.",
			SentenceTranslationTargets: []string{"word"},
		}))
	}

	plan, err := h.StudyDayPlan().EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 3, "one review and the two ready new words")
	kinds := map[domain.StudyDayPlanItemKind]int{}
	positions := make([]int64, len(plan.Items))
	for i, item := range plan.Items {
		kinds[item.Kind]++
		positions[i] = item.Position
	}
	assert.Equal(t, 1, kinds[domain.StudyDayPlanReview])
	assert.Equal(t, 2, kinds[domain.StudyDayPlanNewWord])
	for i, position := range positions {
		assert.Equal(t, int64(i)<<32, position, "plan creation stores sparse positions")
	}

	// Zero plans no new words.
	otherHund := studyWord("de", "hund", "NOUN")
	h.Seeds().SeedBook(t, other, BookSeed{Occurrences: []OccurrenceSeed{{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"}}})
	refs, err := h.StudyCorrections().ListStudyOccurrences(other, otherHund)
	require.NoError(t, err)
	require.NotEmpty(t, refs)
	ref := refs[0]
	sentence, err := h.StudyCorrections().StudyOccurrenceSentence(other, ref)
	require.NoError(t, err)
	materialID, created, err := h.Study().ReserveStudyMaterial(other, otherHund)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialReady(other, materialID, domain.StudyMaterialReadyContent{
		BookID: ref.BookID, AnalysisRunID: ref.AnalysisRunID, CorpusID: ref.CorpusID,
		SentenceOrdinal: ref.SentenceOrdinal, TokenOrdinal: ref.TokenOrdinal,
		Sentence: sentence.Text, TargetWord: otherHund.CanonicalLemma, Gloss: "dog",
		SentenceTranslation: "Here stands the dog.", SentenceTranslationTargets: []string{"dog"},
	}))
	require.NoError(t, h.StudyLanguageSettings().SetStudyNewWordsPerDay(other, Language, 0, now))
	zeroPlan, err := h.StudyDayPlan().EnsureStudyDayPlan(other, Language, now)
	require.NoError(t, err)
	assert.Empty(t, zeroPlan.Items, "setting zero plans no new words")

	// A fresh Paused plan holds none even with ready material.
	casa := studyWord("it", "casa", "NOUN")
	h.Seeds().SeedBook(t, other, BookSeed{Language: "it", Occurrences: []OccurrenceSeed{{Surface: "Casa", Lemma: "casa", UPOS: "NOUN"}}})
	refs, err = h.StudyCorrections().ListStudyOccurrences(other, casa)
	require.NoError(t, err)
	require.NotEmpty(t, refs)
	ref = refs[0]
	sentence, err = h.StudyCorrections().StudyOccurrenceSentence(other, ref)
	require.NoError(t, err)
	materialID, created, err = h.Study().ReserveStudyMaterial(other, casa)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialReady(other, materialID, domain.StudyMaterialReadyContent{
		BookID: ref.BookID, AnalysisRunID: ref.AnalysisRunID, CorpusID: ref.CorpusID,
		SentenceOrdinal: ref.SentenceOrdinal, TokenOrdinal: ref.TokenOrdinal,
		Sentence: sentence.Text, TargetWord: "casa", Gloss: "house",
		SentenceTranslation: "Here stands the house.", SentenceTranslationTargets: []string{"house"},
	}))
	require.NoError(t, h.StudyLanguageSettings().SetStudyLanguageStatus(other, "it", domain.StudyStatusPaused, now))
	pausedPlan, err := h.StudyDayPlan().EnsureStudyDayPlan(other, "it", now)
	require.NoError(t, err)
	assert.Empty(t, pausedPlan.Items, "a fresh Paused plan holds no new words")
}

func studyDayPlanNewWordAnswerScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	haus, buch := studyNoun("haus"), studyNoun("buch")
	readyNewWordCandidate(t, h, owner, haus)
	readyNewWordCandidate(t, h, owner, buch)
	planStore := h.StudyDayPlan()
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 2)

	first := plan.Items[0]
	card, err := planStore.PresentStudyDayPlanNewWord(owner, plan.ID, first.ID, now.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStateNew, card.Progress.Memory.State)
	assert.Equal(t, first.Item, card.Progress.StudyItem)
	assert.NotEmpty(t, card.Material.ID)
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.True(t, now.Add(time.Minute).Equal(stored.StartedAt), "presentation starts the plan")
	assert.True(t, now.Add(time.Minute).Equal(stored.Items[0].ShownAt), "presentation marks the entry shown")

	// A repeat or reveal serves the same bound progress and material without
	// moving either mark.
	repeat, err := planStore.PresentStudyDayPlanNewWord(owner, plan.ID, first.ID, now.Add(2*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, card.Progress.ID, repeat.Progress.ID)
	assert.Equal(t, card.Material.ID, repeat.Material.ID)
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.True(t, now.Add(time.Minute).Equal(stored.StartedAt), "a repeat moves no start mark")
	assert.True(t, now.Add(time.Minute).Equal(stored.Items[0].ShownAt), "a repeat moves no shown mark")

	// Again leaves the entry active with its return threshold and counts one
	// plan answer.
	learning := domain.StudyMemory{State: domain.StudyStateLearning, Due: now.Add(5 * time.Minute), Stability: 1, Difficulty: 5, Reps: 1, LastReview: now.Add(2 * time.Minute)}
	require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: card.Progress.ID, ExpectedReps: 0, Grade: domain.StudyGradeAgain,
		ReviewedAt: now.Add(2 * time.Minute), StudyDay: "2026-11-25", After: learning,
		PlanID: plan.ID, PlanItemID: first.ID, PlanItemKind: domain.StudyDayPlanNewWord,
	}))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 1, stored.AnswerCount)
	assert.True(t, stored.Items[0].Active())
	require.NotNil(t, stored.Items[0].ReturnsAfter)
	again, err := planStore.PresentStudyDayPlanNewWord(owner, plan.ID, first.ID, now.Add(3*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, card.Material.ID, again.Material.ID, "an Again repeat keeps the bound material")

	// Got it completes the entry.
	review := domain.StudyMemory{State: domain.StudyStateReview, Due: domain.NextStudyDayStart(now), Stability: 2, Difficulty: 5, ScheduledDays: 1, Reps: 2, LastReview: now.Add(3 * time.Minute)}
	require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: card.Progress.ID, ExpectedReps: 1, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now.Add(3 * time.Minute), StudyDay: "2026-11-25", After: review,
		PlanID: plan.ID, PlanItemID: first.ID, PlanItemKind: domain.StudyDayPlanNewWord,
	}))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 2, stored.AnswerCount)
	assert.False(t, stored.Items[0].Active(), "Got it completes the new-word entry")
	assert.True(t, now.Add(3*time.Minute).Equal(stored.Items[0].CompletedAt))

	// A stale or missing entry fails closed.
	_, err = planStore.PresentStudyDayPlanNewWord(owner, plan.ID, first.ID, now.Add(5*time.Minute))
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = planStore.PresentStudyDayPlanNewWord(owner, plan.ID, "00000000-0000-4000-8000-000000000001", now.Add(5*time.Minute))
	require.ErrorIs(t, err, domain.ErrNotFound)
}

// currentMaterialID is the ID of the store's current material for a word.
func currentMaterialID(t *testing.T, h Harness, owner string, identity domain.StudyItem) string {
	t.Helper()
	materials, err := h.Study().ListCurrentStudyMaterial(owner, Language)
	require.NoError(t, err)
	for _, material := range materials {
		if material.ItemKind == identity.ItemKind && material.CanonicalLemma == identity.CanonicalLemma &&
			material.UPOS == identity.UPOS && material.LexicalDiscriminator == identity.LexicalDiscriminator {
			return material.ID
		}
	}
	t.Fatalf("no current material for %s", identity.CanonicalLemma)
	return ""
}

func studyDayPlanFirstFillOnceScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	planStore, settings := h.StudyDayPlan(), h.StudyLanguageSettings()
	haus := studyNoun("haus")
	hausMaterial, hausRef := pendingNewWordCandidate(t, h, owner, haus)

	// A pending material that is not waiting on reading blocks the fill: the
	// plan has never held an entry, stays empty and is not finished.
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	assert.Empty(t, plan.Items, "a never-held plan waits while material is being prepared")
	assert.Equal(t, "2026-11-25", plan.StudyDay)
	again, err := planStore.EnsureStudyDayPlan(owner, Language, now.Add(time.Second))
	require.NoError(t, err)
	assert.Equal(t, plan.ID, again.ID)
	assert.Empty(t, again.Items)

	// Once no material is being prepared, the plan is filled once with the
	// ready word, up to the setting.
	settleNewWordCandidate(t, h, owner, haus, hausMaterial, hausRef)
	filled, err := planStore.EnsureStudyDayPlan(owner, Language, now.Add(2*time.Second))
	require.NoError(t, err)
	require.Len(t, filled.Items, 1)
	assert.Equal(t, haus, filled.Items[0].Item)
	assert.Equal(t, domain.StudyDayPlanNewWord, filled.Items[0].Kind)
	assert.Equal(t, Language, filled.Items[0].Item.Language)
	assert.Equal(t, int64(0), filled.Items[0].Position)
	assert.False(t, filled.Finished(), "one active entry is not finished")

	// Later ready material adds nothing once the plan holds an entry.
	readyNewWordCandidate(t, h, owner, studyNoun("buch"))
	after, err := planStore.EnsureStudyDayPlan(owner, Language, now.Add(3*time.Second))
	require.NoError(t, err)
	assert.Equal(t, filled.Items, after.Items, "a plan that has held an entry never grows")

	// Ready words reaching New words a day fill the plan even while another
	// candidate's material is still pending.
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, "it", 5, now))
	libro := studyWord("it", "libro", "NOUN")
	_, _ = pendingNewWordCandidate(t, h, owner, libro)
	waiting, err := planStore.EnsureStudyDayPlan(owner, "it", now)
	require.NoError(t, err)
	assert.Empty(t, waiting.Items, "the pending word is still being prepared")
	for _, lemma := range []string{"casa", "acqua", "tempo", "giorno", "notte"} {
		readyNewWordCandidate(t, h, owner, studyWord("it", lemma, "NOUN"))
	}
	filledIt, err := planStore.EnsureStudyDayPlan(owner, "it", now.Add(time.Second))
	require.NoError(t, err)
	require.Len(t, filledIt.Items, 5, "ready words reaching the setting fill the plan")
	for _, item := range filledIt.Items {
		assert.NotEqual(t, libro, item.Item, "the pending word is not planned")
	}
}

func studyDayPlanFirstCreationPartialReadyScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	planStore, settings := h.StudyDayPlan(), h.StudyLanguageSettings()
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 10, now))

	readyNewWordCandidate(t, h, owner, studyNoun("haus"))
	pendingLemmas := []string{"buch", "tisch", "kind", "wasser", "zeit", "tag", "jahr", "hand", "welt"}
	type pendingWord struct {
		identity domain.StudyItem
		material string
		ref      domain.StudyOccurrenceRef
	}
	pending := make([]pendingWord, 0, len(pendingLemmas))
	for _, lemma := range pendingLemmas {
		identity := studyNoun(lemma)
		material, ref := pendingNewWordCandidate(t, h, owner, identity)
		pending = append(pending, pendingWord{identity: identity, material: material, ref: ref})
	}

	// One ready word and nine preparing, below the setting of ten: the new plan
	// must not lock in the partial batch.
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	assert.Empty(t, plan.Items, "a partial ready batch waits while material is being prepared")
	assert.False(t, plan.Finished(), "a plan with no entries is not finished")

	// Nine ready words while the last is still preparing is still partial.
	for _, word := range pending[:8] {
		settleNewWordCandidate(t, h, owner, word.identity, word.material, word.ref)
	}
	stillWaiting, err := planStore.EnsureStudyDayPlan(owner, Language, now.Add(time.Second))
	require.NoError(t, err)
	assert.Empty(t, stillWaiting.Items, "nine ready words below the setting wait for the last")
	assert.Equal(t, plan.ID, stillWaiting.ID)

	// The tenth ready word reaches the setting and fills the plan once.
	last := pending[8]
	settleNewWordCandidate(t, h, owner, last.identity, last.material, last.ref)
	filled, err := planStore.EnsureStudyDayPlan(owner, Language, now.Add(2*time.Second))
	require.NoError(t, err)
	assert.Len(t, planNewWordEntries(filled), 10, "ready words reaching the setting fill the first plan")

	// When preparation settles without reaching the setting, the plan fills
	// with the ready words it has.
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, "it", 10, now))
	libro := studyWord("it", "libro", "NOUN")
	readyNewWordCandidate(t, h, owner, libro)
	casa := studyWord("it", "casa", "NOUN")
	casaMaterial, _ := pendingNewWordCandidate(t, h, owner, casa)
	waiting, err := planStore.EnsureStudyDayPlan(owner, "it", now)
	require.NoError(t, err)
	assert.Empty(t, waiting.Items, "a partial ready batch waits while material is being prepared")
	require.NoError(t, h.Study().RecordStudyMaterialUnpreparable(owner, casaMaterial, "no dictionary entry"))
	settled, err := planStore.EnsureStudyDayPlan(owner, "it", now.Add(time.Second))
	require.NoError(t, err)
	require.Len(t, planNewWordEntries(settled), 1, "settled preparation fills the never-held plan")
	assert.Equal(t, libro, settled.Items[0].Item)
}

func studyDayPlanFirstCreationWithReviewScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	dueReviewProgress(t, h, owner, now, "weg")
	readyNewWordCandidate(t, h, owner, studyNoun("haus"))
	_, _ = pendingNewWordCandidate(t, h, owner, studyNoun("buch"))
	plan, err := h.StudyDayPlan().EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 2, "a plan with a due review commits its ready new word without waiting")
	kinds := map[domain.StudyDayPlanItemKind]int{}
	for _, item := range plan.Items {
		kinds[item.Kind]++
	}
	assert.Equal(t, 1, kinds[domain.StudyDayPlanReview])
	assert.Equal(t, 1, kinds[domain.StudyDayPlanNewWord])
}

func studyDayPlanNeverHeldPlanUsesLiveSettingScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	planStore, settings := h.StudyDayPlan(), h.StudyLanguageSettings()
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 0, now))
	for _, lemma := range []string{"haus", "buch", "tisch", "kind", "wasser"} {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	zero, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	assert.Empty(t, zero.Items, "a zero setting plans no new words")
	assert.False(t, zero.Finished())

	// Raising the setting itself does not fill a never-held plan.
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 5, now.Add(time.Minute)))
	unchanged, err := planStore.GetStudyDayPlan(owner, Language, domain.StudyDay(now))
	require.NoError(t, err)
	assert.Empty(t, unchanged.Items, "a setting change does not fill a zero-item plan")

	// A later ensure fills it with the current effective setting.
	filled, err := planStore.EnsureStudyDayPlan(owner, Language, now.Add(2*time.Minute))
	require.NoError(t, err)
	require.Equal(t, 5, planActiveNewWordCount(filled), "a later ensure fills up to the current setting")

	// The same live-value rule holds for a status change: a Paused zero-item
	// plan stays empty when the status moves to Acquiring until ensure runs.
	readyNewWordCandidate(t, h, owner, studyWord("it", "casa", "NOUN"))
	require.NoError(t, settings.SetStudyLanguageStatus(owner, "it", domain.StudyStatusPaused, now))
	paused, err := planStore.EnsureStudyDayPlan(owner, "it", now)
	require.NoError(t, err)
	assert.Empty(t, paused.Items, "a fresh Paused plan holds no new words")
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, "it", domain.StudyStatusAcquiring, now.Add(time.Minute)))
	resumed, err := planStore.GetStudyDayPlan(owner, "it", domain.StudyDay(now))
	require.NoError(t, err)
	assert.Empty(t, resumed.Items, "a status change does not fill a zero-item plan")
	filledIt, err := planStore.EnsureStudyDayPlan(owner, "it", now.Add(2*time.Minute))
	require.NoError(t, err)
	require.Len(t, filledIt.Items, 1, "a later ensure fills with the current status")
	assert.Equal(t, "casa", filledIt.Items[0].Item.CanonicalLemma)
}

func studyDayPlanOrphanedPendingMaterialScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	planStore := h.StudyDayPlan()
	readyNewWordCandidate(t, h, owner, studyNoun("haus"))

	orphanIdentity := studyWord(Language, "hund", "NOUN")
	bookID := h.Seeds().SeedBook(t, owner, BookSeed{
		Language:    Language,
		Occurrences: []OccurrenceSeed{{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"}},
	})
	occurrences, err := h.LemmaReview().ListLemmaReviewOccurrences(owner, bookID, "Hund")
	require.NoError(t, err)
	require.Len(t, occurrences, 1)
	orphanMaterial, created, err := h.Study().ReserveStudyMaterial(owner, orphanIdentity)
	require.NoError(t, err)
	require.True(t, created)

	// The pending candidate blocks the partial first plan while its source is
	// still in the Corpus.
	waiting, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	assert.Empty(t, waiting.Items, "a pending current candidate waits while material is being prepared")

	// Excluding its last source orphans the pending material, which no longer
	// counts as being prepared.
	excluded := domain.LemmaReviewProposal{
		OwnerID: owner, BookID: bookID, Language: Language, Surface: "Hund",
		Action: "exclude", Lemma: "", Occurrences: occurrences,
		NormalizationProfile: "german-post-1996", NormalizationVersion: "6",
	}
	require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(excluded, previewProposal(t, h, excluded)))
	require.NotEmpty(t, orphanMaterial)
	filled, err := planStore.EnsureStudyDayPlan(owner, Language, now.Add(time.Second))
	require.NoError(t, err)
	require.Len(t, filled.Items, 1, "orphaned pending material does not stop the partial first fill")
	assert.Equal(t, "haus", filled.Items[0].Item.CanonicalLemma)
}

func studyDayPlanStaleSwapScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	haus, buch, hund := studyNoun("haus"), studyNoun("buch"), studyNoun("hund")
	readyNewWordCandidate(t, h, owner, haus)
	readyNewWordCandidate(t, h, owner, buch)
	planStore := h.StudyDayPlan()
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 2)
	assert.Equal(t, haus, planEntry(t, plan, "haus").Item)
	assert.Equal(t, buch, planEntry(t, plan, "buch").Item)

	// More ready material adds nothing before the plan starts.
	readyNewWordCandidate(t, h, owner, hund)
	fixed, err := planStore.EnsureStudyDayPlan(owner, Language, now.Add(time.Minute))
	require.NoError(t, err)
	require.Len(t, fixed.Items, 2, "a plan that holds entries never grows")
	assert.Equal(t, plan.Items, fixed.Items)

	// A stale unshown new word is swapped in place for the next ready
	// candidate, even after the plan started.
	require.NoError(t, planStore.StartStudyDayPlan(owner, plan.ID, now.Add(2*time.Minute)))
	require.NoError(t, h.StudyCorrections().SupersedeStudyMaterial(owner, currentMaterialID(t, h, owner, haus)))
	hausEntry := planEntry(t, fixed, "haus")
	swapped, didSwap, err := planStore.SwapStaleStudyDayPlanNewWord(owner, plan.ID, hausEntry.ID, now.Add(4*time.Minute))
	require.NoError(t, err)
	require.True(t, didSwap)
	assert.Equal(t, hausEntry.ID, swapped.ID, "the same entry row holds the replacement")
	assert.Equal(t, hausEntry.Position, swapped.Position, "the entry keeps its position")
	assert.Equal(t, hund, swapped.Item)
	assert.True(t, swapped.ShownAt.IsZero())
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	require.Len(t, stored.Items, 2, "a swap adds no entry")
	assert.Equal(t, hausEntry.ID, planEntry(t, stored, "hund").ID)
	assert.Equal(t, 2, stored.Remaining(), "a swap changes no count")

	card, err := planStore.PresentStudyDayPlanNewWord(owner, plan.ID, hausEntry.ID, now.Add(5*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, hund, card.Progress.StudyItem)

	// A stale entry with no ready candidate is left unshown and unfinished.
	require.NoError(t, h.StudyCorrections().SupersedeStudyMaterial(owner, currentMaterialID(t, h, owner, buch)))
	buchEntry := planEntry(t, stored, "buch")
	unchanged, didSwap, err := planStore.SwapStaleStudyDayPlanNewWord(owner, plan.ID, buchEntry.ID, now.Add(6*time.Minute))
	require.NoError(t, err)
	assert.False(t, didSwap)
	assert.Equal(t, buch, unchanged.Item)
	_, err = planStore.PresentStudyDayPlanNewWord(owner, plan.ID, buchEntry.ID, now.Add(7*time.Minute))
	require.ErrorIs(t, err, domain.ErrNotFound)
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	remaining := planEntry(t, stored, "buch")
	assert.True(t, remaining.Active(), "the stale entry is not completed or removed")
	assert.True(t, remaining.ShownAt.IsZero())
	assert.Equal(t, 2, stored.Remaining())
	assert.False(t, stored.Finished(), "a stale entry never strands N left as finished")
}

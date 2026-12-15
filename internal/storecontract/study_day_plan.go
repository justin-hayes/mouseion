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
	items := make([]domain.StudyBatchItem, 0, len(lemmas))
	for _, lemma := range lemmas {
		identity := studyNoun(lemma)
		items = append(items, domain.StudyBatchItem{
			StudyItem: identity, MaterialID: readyStudyWord(t, h.Study(), owner, identity),
		})
	}
	_, err := h.StudyProgress().TakeStudyBatch(owner, Language, domain.StudyDay(now), now, 1, items)
	require.NoError(t, err)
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
		{Name: "plan entries leave for their reason, and a same-day Discard undo restores one in its place", Run: studyDayPlanRemovalScenario},
		{Name: "a Discard undone on the next Study day leaves the old plan unchanged", Run: studyDayPlanNextDayUndoScenario},
		{Name: "an Unsuitable-context report on a Review context leaves the plan entry", Run: studyDayPlanReviewContextReportScenario},
		{Name: "a Production exclude leaves today's plan entry ineligible, a same-day undo restores it, and fresh include, other reasons, a lapse and a later day leave guards intact", Run: studyDayPlanProductionIneligibleScenario},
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
	assert.True(t, entry.Active(), "a Review-context report is not introducing material")
	assert.Empty(t, entry.RemovedReason)
	assert.Equal(t, 1, stored.Remaining())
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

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
	}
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
	assert.Equal(t, []int64{0, 1}, []int64{first.Items[0].Position, first.Items[1].Position})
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

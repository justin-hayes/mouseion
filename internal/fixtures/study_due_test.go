package fixtures_test

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeededDueReviewsAreCounted(t *testing.T) {
	store := fixtures.NewStore()
	now := time.Date(2026, time.November, 26, 9, 0, 0, 0, time.UTC)
	due, err := store.CountStudyReviewsDue(t.Context(), fixtures.OwnerID, "de", now)
	require.NoError(t, err)
	assert.Zero(t, due)

	store.SeedDueStudyReviews(fixtures.OwnerID, 3, now)
	due, err = store.CountStudyReviewsDue(t.Context(), fixtures.OwnerID, "de", now)
	require.NoError(t, err)
	assert.Equal(t, 3, due)
	due, err = store.CountStudyReviewsDue(t.Context(), fixtures.OwnerID, "it", now)
	require.NoError(t, err)
	assert.Zero(t, due, "the count is the language's")
}

func TestDueReviewsAreCountedPerLanguage(t *testing.T) {
	store := fixtures.NewStore()
	now := time.Date(2026, time.November, 26, 9, 0, 0, 0, time.UTC)
	due, err := store.CountStudyReviewsDueByLanguage(t.Context(), fixtures.OwnerID, now)
	require.NoError(t, err)
	assert.Empty(t, due)

	store.SeedDueStudyReviews(fixtures.OwnerID, 3, now)
	due, err = store.CountStudyReviewsDueByLanguage(t.Context(), fixtures.OwnerID, now)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"de": 3}, due)
}

func TestIncompletePlanEntriesAreCountedPerLanguage(t *testing.T) {
	store := fixtures.NewStore()
	now := time.Date(2026, time.November, 26, 9, 0, 0, 0, time.UTC)
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "de", 2, now)
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "it", 1, now)
	german, err := store.EnsureStudyDayPlan(t.Context(), fixtures.OwnerID, "de", now)
	require.NoError(t, err)
	require.Len(t, german.Items, 2)
	italian, err := store.EnsureStudyDayPlan(t.Context(), fixtures.OwnerID, "it", now)
	require.NoError(t, err)
	require.Len(t, italian.Items, 1)

	counts, err := store.CountIncompleteStudyDayPlanItemsByLanguage(t.Context(), fixtures.OwnerID, now)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"de": 2, "it": 1}, counts)

	// Completing an entry leaves the grouped count; another day and learner
	// have none of today's plans.
	item := german.Items[0]
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	var word domain.StudyProgress
	for _, candidate := range progress {
		if candidate.StudyItem == item.Item {
			word = candidate
		}
	}
	require.NotEmpty(t, word.ID)
	after := word.Memory
	after.Reps++
	require.NoError(t, store.RecordStudyGrade(t.Context(), fixtures.OwnerID, domain.StudyGradeRecord{
		ProgressID: word.ID, ExpectedReps: word.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now, StudyDay: domain.StudyDay(now), After: after,
		PlanID: german.ID, PlanItemID: item.ID, PlanItemKind: item.Kind,
	}))
	counts, err = store.CountIncompleteStudyDayPlanItemsByLanguage(t.Context(), fixtures.OwnerID, now)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"de": 1, "it": 1}, counts)

	nextDay, err := store.CountIncompleteStudyDayPlanItemsByLanguage(t.Context(), fixtures.OwnerID, now.AddDate(0, 0, 1))
	require.NoError(t, err)
	assert.Empty(t, nextDay)
	other, err := store.CountIncompleteStudyDayPlanItemsByLanguage(t.Context(), "someone-else", now)
	require.NoError(t, err)
	assert.Empty(t, other)
}

func TestStudyDayPlanHeldLanguages(t *testing.T) {
	store := fixtures.NewStore()
	now := time.Date(2026, time.November, 26, 9, 0, 0, 0, time.UTC)
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "de", 2, now)
	german, err := store.EnsureStudyDayPlan(t.Context(), fixtures.OwnerID, "de", now)
	require.NoError(t, err)
	require.Len(t, german.Items, 2)
	italian, err := store.EnsureStudyDayPlan(t.Context(), fixtures.OwnerID, "it", now)
	require.NoError(t, err)
	require.Empty(t, italian.Items, "a zero-entry plan has never held an entry")

	held, err := store.StudyDayPlanHeldLanguages(t.Context(), fixtures.OwnerID, now)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"de": true}, held)

	// Completing an entry keeps the plan held; another day and learner have
	// no plans.
	item := german.Items[0]
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	var word domain.StudyProgress
	for _, candidate := range progress {
		if candidate.StudyItem == item.Item {
			word = candidate
		}
	}
	require.NotEmpty(t, word.ID)
	after := word.Memory
	after.Reps++
	require.NoError(t, store.RecordStudyGrade(t.Context(), fixtures.OwnerID, domain.StudyGradeRecord{
		ProgressID: word.ID, ExpectedReps: word.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now, StudyDay: domain.StudyDay(now), After: after,
		PlanID: german.ID, PlanItemID: item.ID, PlanItemKind: item.Kind,
	}))
	held, err = store.StudyDayPlanHeldLanguages(t.Context(), fixtures.OwnerID, now)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"de": true}, held, "a completed entry still leaves the plan held")

	nextDay, err := store.StudyDayPlanHeldLanguages(t.Context(), fixtures.OwnerID, now.AddDate(0, 0, 1))
	require.NoError(t, err)
	assert.Empty(t, nextDay)
	other, err := store.StudyDayPlanHeldLanguages(t.Context(), "someone-else", now)
	require.NoError(t, err)
	assert.Empty(t, other)
}

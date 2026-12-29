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
	for _, status := range []StudyStatus{StudyStatusAcquiring, StudyStatusMaintaining, StudyStatusPaused} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			same, err := RecomputeStudyDayPlanForStatus(plan, status, status, now)
			require.NoError(t, err)
			assert.Equal(t, plan, same, "the same status changes nothing and does not re-spread")
		})
	}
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
	updated, err := RecomputeStudyDayPlanForStatus(plan, StudyStatusAcquiring, StudyStatusMaintaining, now)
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
		updated, err := RecomputeStudyDayPlanForStatus(plan, previous, StudyStatusPaused, now)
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

func TestRecomputeStudyDayPlanForStatusMovingBackTowardAcquiringChangesNothing(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	statusAt := now.Add(time.Minute)
	shownAt := now.Add(2 * time.Minute)
	items := []StudyDayPlanItem{
		statusPlanReview("r1", 0),
		statusPlanNewWord("n1", 1<<32),
		statusPlanNewWord("n2", 2<<32),
		statusPlanProduction("p1", "review", 3<<32, StudyDayPlanProductionReview),
		statusPlanProduction("p2", "first", 4<<32, StudyDayPlanFirstProduction),
		statusPlanProduction("p3", "shown", 5<<32, StudyDayPlanFirstProduction),
		statusPlanNewWord("n3", 6<<32),
	}
	items[1].ShownAt = shownAt
	items[2].RemovedAt, items[2].RemovedReason = statusAt, StudyDayPlanRemovedStatus
	items[3].RemovedAt, items[3].RemovedReason = statusAt, StudyDayPlanRemovedStatus
	items[4].RemovedAt, items[4].RemovedReason = statusAt, StudyDayPlanRemovedStatus
	items[5].ShownAt = shownAt
	items[6].RemovedAt, items[6].RemovedReason = statusAt, StudyDayPlanRemovedSetting
	plan := StudyDayPlan{Language: "de", Items: items}
	for _, tc := range []struct {
		name             string
		previous, status StudyStatus
	}{
		{"maintaining to acquiring", StudyStatusMaintaining, StudyStatusAcquiring},
		{"paused to maintaining", StudyStatusPaused, StudyStatusMaintaining},
		{"paused to acquiring", StudyStatusPaused, StudyStatusAcquiring},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			updated, err := RecomputeStudyDayPlanForStatus(plan, tc.previous, tc.status, now)
			require.NoError(t, err)
			assert.Equal(t, plan, updated, "moving back adds nothing and restores nothing that day")
		})
	}
}

func TestRecomputeStudyDayPlanForStatusEmptyPreviousIsAcquiring(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	for _, tc := range []struct {
		name   string
		status StudyStatus
	}{
		{"maintaining", StudyStatusMaintaining},
		{"paused", StudyStatusPaused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			items := []StudyDayPlanItem{
				statusPlanReview("r1", 0),
				statusPlanNewWord("n1", 1<<32),
				statusPlanProduction("p1", "p1", 2<<32, StudyDayPlanFirstProduction),
			}
			plan := StudyDayPlan{Language: "de", Items: items}
			updated, err := RecomputeStudyDayPlanForStatus(plan, "", tc.status, now)
			require.NoError(t, err)
			byID := statusPlanByID(updated)
			assert.Equal(t, StudyDayPlanRemovedStatus, byID["n1"].RemovedReason, "an empty previous status is Acquiring")
			if tc.status == StudyStatusPaused {
				assert.Equal(t, StudyDayPlanRemovedStatus, byID["p1"].RemovedReason, "Paused removes unshown Production too")
			} else {
				assert.True(t, byID["p1"].Active(), "Maintaining leaves Production entries alone")
			}
		})
	}
}

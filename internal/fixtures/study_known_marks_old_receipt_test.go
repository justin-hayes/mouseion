package fixtures

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An older mark receipt naming a Production plan entry never reopens that
// Production entry on Undo, while the recognition entry it also names is
// restored (ADR 0207 §§3–4).
func TestFixtureOldMarkReceiptNeverReopensProductionEntry(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	word := domain.WordItem("de", "haus", "NOUN", "")
	progressID := store.SeedDueRecognitionCard(OwnerID, word, domain.StudyMaterialReadyContent{
		BookID: BookID, Sentence: "Das Haus steht hier.", TargetWord: "Haus",
		Gloss: "house", SentenceTranslation: "The house stands here.",
	}, now)
	change, err := store.SetStudyProductionChoice(ctx, OwnerID, "de", progressID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	require.True(t, change.Changed)
	require.NoError(t, store.RecordStudyProductionGrade(ctx, OwnerID, domain.StudyProductionGradeRecord{
		ProgressID: progressID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now, StudyDay: domain.StudyDay(now),
		After: domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.Add(-time.Hour), Stability: 30,
			Difficulty: 5, ScheduledDays: 30, Reps: 1, LastReview: now.Add(-72 * time.Hour),
		},
	}))

	plan, err := store.EnsureStudyDayPlan(ctx, OwnerID, "de", now)
	require.NoError(t, err)
	var reviewEntry, productionEntry domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanReview {
			reviewEntry = item
		}
		if item.Kind == domain.StudyDayPlanProductionReview {
			productionEntry = item
		}
	}
	require.NotEmpty(t, reviewEntry.ID, "the plan has a recognition review entry")
	require.NotEmpty(t, productionEntry.ID, "the plan has a Production review entry")

	actionAt := now.Add(time.Hour)
	marked, err := store.MarkStudyWordsKnown(ctx, OwnerID, "de", []domain.StudyItem{word}, domain.StudyKnownMarkRow, actionAt)
	require.NoError(t, err)
	require.Equal(t, 1, marked.Count)

	// Simulate an older receipt that removed the Production entry too with
	// marked_known and saved its ID on the mark event.
	require.NoError(t, store.RemoveStudyDayPlanItem(ctx, OwnerID, plan.ID, productionEntry.ID, domain.StudyDayPlanRemovedMarkedKnown, actionAt))
	store.mu.Lock()
	foundEvent := false
	for i := range store.studyKnownMarkEvents {
		event := &store.studyKnownMarkEvents[i]
		if event.OwnerID != OwnerID || event.BatchID != marked.ID || event.Action != domain.StudyKnownMarkActionMark {
			continue
		}
		event.RemovedPlanItemIDs = append(event.RemovedPlanItemIDs, productionEntry.ID)
		foundEvent = true
	}
	store.mu.Unlock()
	require.True(t, foundEvent, "the mark event was found for the older receipt")

	require.NoError(t, store.UndoStudyKnownMarkBatch(ctx, OwnerID, marked.ID, actionAt.Add(10*time.Minute)))
	stored, err := store.GetStudyDayPlan(ctx, OwnerID, "de", domain.StudyDay(now))
	require.NoError(t, err)
	var restoredReview, keptProduction domain.StudyDayPlanItem
	for _, item := range stored.Items {
		switch item.ID {
		case reviewEntry.ID:
			restoredReview = item
		case productionEntry.ID:
			keptProduction = item
		}
	}
	require.NotEmpty(t, restoredReview.ID)
	assert.True(t, restoredReview.Active(), "the recognition entry named by the receipt is restored")
	assert.Equal(t, reviewEntry.Position, restoredReview.Position)
	require.NotEmpty(t, keptProduction.ID)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, keptProduction.RemovedReason, "the older receipt never reopens a Production entry")
	assert.True(t, actionAt.Equal(keptProduction.RemovedAt), "the removed Production entry keeps its removal time")
	discards, err := store.ListStudyDiscards(ctx, OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards, "the Undo deletes the Marked known row")
}

package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNamedActiveStudyDayPlanItem(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	identity := WordItem("de", "haus", "NOUN", "")
	progress := StudyProgress{
		ID: "progress", StudyItem: identity,
		Memory: StudyMemory{State: StudyStateReview, Reps: 2},
	}
	entry := StudyDayPlanItem{
		ID: "entry", PlanID: "plan", Kind: StudyDayPlanFirstProduction, Item: identity,
	}
	plan := StudyDayPlan{
		ID: "plan", Language: "de", Items: []StudyDayPlanItem{entry},
	}
	otherItem := entry
	otherItem.Item = WordItem("de", "buch", "NOUN", "")
	completed := entry
	completed.CompletedAt = now
	removed := entry
	removed.RemovedAt = now
	otherKind := entry
	otherKind.Kind = StudyDayPlanProductionReview

	tests := []struct {
		name           string
		plan           StudyDayPlan
		planID, itemID string
		kind           StudyDayPlanItemKind
		want           bool
	}{
		{name: "the named active entry matches", plan: plan, planID: "plan", itemID: "entry", kind: StudyDayPlanFirstProduction, want: true},
		{name: "a different plan ID does not match", plan: plan, planID: "other-plan", itemID: "entry", kind: StudyDayPlanFirstProduction},
		{name: "a different plan language does not match", plan: StudyDayPlan{ID: "plan", Language: "fr", Items: plan.Items}, planID: "plan", itemID: "entry", kind: StudyDayPlanFirstProduction},
		{name: "a different entry ID does not match", plan: plan, planID: "plan", itemID: "other-entry", kind: StudyDayPlanFirstProduction},
		{name: "a completed entry does not match", plan: StudyDayPlan{ID: "plan", Language: "de", Items: []StudyDayPlanItem{completed}}, planID: "plan", itemID: "entry", kind: StudyDayPlanFirstProduction},
		{name: "a removed entry does not match", plan: StudyDayPlan{ID: "plan", Language: "de", Items: []StudyDayPlanItem{removed}}, planID: "plan", itemID: "entry", kind: StudyDayPlanFirstProduction},
		{name: "an entry of another kind does not match", plan: StudyDayPlan{ID: "plan", Language: "de", Items: []StudyDayPlanItem{otherKind}}, planID: "plan", itemID: "entry", kind: StudyDayPlanFirstProduction},
		{name: "an entry of another word does not match", plan: StudyDayPlan{ID: "plan", Language: "de", Items: []StudyDayPlanItem{otherItem}}, planID: "plan", itemID: "entry", kind: StudyDayPlanFirstProduction},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := NamedActiveStudyDayPlanItem(tc.plan, tc.planID, tc.itemID, tc.kind, progress)
			require.Equal(t, tc.want, ok)
			if tc.want {
				assert.Equal(t, entry, got)
			}
		})
	}

	upperProgress := progress
	upperProgress.Language = "DE"
	_, ok := NamedActiveStudyDayPlanItem(plan, "plan", "entry", StudyDayPlanFirstProduction, upperProgress)
	assert.True(t, ok, "the word language is normalized before comparing with the plan")
}

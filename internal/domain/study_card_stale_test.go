package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestStudyCardStale holds the one rule that decides whether a card answer is
// stale: the word was withdrawn, its reps changed, the current material was
// replaced, or the shown material no longer counts under the rule.
func TestStudyCardStale(t *testing.T) {
	t.Parallel()
	const (
		currentMaterial   = "material-current"
		refreshedMaterial = "material-refreshed"
		otherWordMaterial = "material-other-word"
		missingMaterial   = "material-missing"
		expectedReps      = int64(2)
	)

	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	base := StudyProgress{
		MaterialID: currentMaterial,
		Memory:     StudyMemory{Reps: expectedReps, LastReview: now.Add(-time.Hour)},
	}
	corrected := base
	corrected.CorrectedAt = now
	answeredAfterCorrection := corrected
	answeredAfterCorrection.Memory.LastReview = now.Add(time.Minute)
	withdrawn := base
	withdrawn.Withdrawn = true

	cases := []struct {
		name            string
		progress        StudyProgress
		expectedReps    int64
		shownMaterialID string
		rule            StudyCardMaterialRule
		sameWord        bool
		replaced        bool
		want            bool
	}{
		{
			name: "same reps and same material count under exact", progress: base, expectedReps: expectedReps,
			shownMaterialID: currentMaterial, rule: StudyCardMaterialExact, want: false,
		},
		{
			name: "same reps and same material count after a refresh", progress: base, expectedReps: expectedReps,
			shownMaterialID: currentMaterial, rule: StudyCardMaterialSameWordAfterRefresh, want: false,
		},
		{
			name: "empty shown material counts under exact", progress: base, expectedReps: expectedReps,
			shownMaterialID: "", rule: StudyCardMaterialExact, want: false,
		},
		{
			name: "empty shown material counts after a refresh", progress: base, expectedReps: expectedReps,
			shownMaterialID: "", rule: StudyCardMaterialSameWordAfterRefresh, want: false,
		},
		{
			name: "different reps are stale under exact", progress: base, expectedReps: expectedReps + 1,
			shownMaterialID: currentMaterial, rule: StudyCardMaterialExact, want: true,
		},
		{
			name: "different reps are stale after a refresh", progress: base, expectedReps: expectedReps + 1,
			shownMaterialID: currentMaterial, rule: StudyCardMaterialSameWordAfterRefresh, want: true,
		},
		{
			name: "a withdrawn word is stale under exact", progress: withdrawn, expectedReps: expectedReps,
			shownMaterialID: "", rule: StudyCardMaterialExact, want: true,
		},
		{
			name: "a withdrawn word is stale after a refresh", progress: withdrawn, expectedReps: expectedReps,
			shownMaterialID: currentMaterial, rule: StudyCardMaterialSameWordAfterRefresh, want: true,
		},
		{
			name: "refreshed material of the same word is stale under exact", progress: base, expectedReps: expectedReps,
			shownMaterialID: refreshedMaterial, rule: StudyCardMaterialExact, sameWord: true, want: true,
		},
		{
			name: "refreshed material of the same word counts after a refresh", progress: base, expectedReps: expectedReps,
			shownMaterialID: refreshedMaterial, rule: StudyCardMaterialSameWordAfterRefresh, sameWord: true, want: false,
		},
		{
			name: "another word's material is stale under exact", progress: base, expectedReps: expectedReps,
			shownMaterialID: otherWordMaterial, rule: StudyCardMaterialExact, sameWord: false, want: true,
		},
		{
			name: "another word's material is stale after a refresh", progress: base, expectedReps: expectedReps,
			shownMaterialID: otherWordMaterial, rule: StudyCardMaterialSameWordAfterRefresh, sameWord: false, want: true,
		},
		{
			name: "a missing material is stale under exact", progress: base, expectedReps: expectedReps,
			shownMaterialID: missingMaterial, rule: StudyCardMaterialExact, sameWord: false, want: true,
		},
		{
			name: "a missing material is stale after a refresh", progress: base, expectedReps: expectedReps,
			shownMaterialID: missingMaterial, rule: StudyCardMaterialSameWordAfterRefresh, sameWord: false, want: true,
		},
		{
			name: "a corrected word's refreshed material is stale under exact", progress: corrected, expectedReps: expectedReps,
			shownMaterialID: refreshedMaterial, rule: StudyCardMaterialExact, sameWord: true, want: true,
		},
		{
			name: "a corrected word's refreshed material is stale after a refresh", progress: corrected, expectedReps: expectedReps,
			shownMaterialID: refreshedMaterial, rule: StudyCardMaterialSameWordAfterRefresh, sameWord: true, want: true,
		},
		{
			name: "a corrected word's empty shown material still counts under exact", progress: corrected, expectedReps: expectedReps,
			shownMaterialID: "", rule: StudyCardMaterialExact, want: false,
		},
		{
			name: "a corrected word's empty shown material still counts after a refresh", progress: corrected, expectedReps: expectedReps,
			shownMaterialID: "", rule: StudyCardMaterialSameWordAfterRefresh, want: false,
		},
		{
			name: "a word answered since its correction counts refreshed material", progress: answeredAfterCorrection, expectedReps: expectedReps,
			shownMaterialID: refreshedMaterial, rule: StudyCardMaterialSameWordAfterRefresh, sameWord: true, want: false,
		},
		{
			name: "a replaced current material is stale with an empty shown material under exact", progress: base, expectedReps: expectedReps,
			shownMaterialID: "", rule: StudyCardMaterialExact, replaced: true, want: true,
		},
		{
			name: "a replaced current material is stale with an empty shown material after a refresh", progress: base, expectedReps: expectedReps,
			shownMaterialID: "", rule: StudyCardMaterialSameWordAfterRefresh, replaced: true, want: true,
		},
		{
			name: "a replaced current material is stale with the matching shown material under exact", progress: base, expectedReps: expectedReps,
			shownMaterialID: currentMaterial, rule: StudyCardMaterialExact, replaced: true, want: true,
		},
		{
			name: "a replaced current material is stale with the matching shown material after a refresh", progress: base, expectedReps: expectedReps,
			shownMaterialID: currentMaterial, rule: StudyCardMaterialSameWordAfterRefresh, replaced: true, want: true,
		},
		{
			name: "a replaced current material is stale with refreshed same-word material after a refresh", progress: base, expectedReps: expectedReps,
			shownMaterialID: refreshedMaterial, rule: StudyCardMaterialSameWordAfterRefresh, sameWord: true, replaced: true, want: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, StudyCardStale(tc.progress, tc.expectedReps, tc.shownMaterialID, tc.rule, tc.sameWord, tc.replaced))
		})
	}
}

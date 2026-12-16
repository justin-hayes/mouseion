//go:build integration

package webapp

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// reserveMaterial gives a German noun current material in the state, so a test
// states what Today counts without preparing anything.
func (s *studyHarness) reserveMaterial(lemma string, state domain.StudyMaterialState) {
	s.t.Helper()
	require.Contains(s.t, []domain.StudyMaterialState{domain.StudyMaterialPending, domain.StudyMaterialUnpreparable}, state, "only pending and unpreparable material is seeded")
	id, created, err := s.store.ReserveStudyMaterial(s.ctx, s.owner.ID, domain.StudyItem{Language: "de", CanonicalLemma: lemma, UPOS: "NOUN"})
	require.NoError(s.t, err)
	require.True(s.t, created)
	if state == domain.StudyMaterialUnpreparable {
		require.NoError(s.t, s.store.RecordStudyMaterialUnpreparable(s.ctx, s.owner.ID, id, domain.StudyOmissionMeaning))
	}
}

// TestStudyTodayLeavesWordsInStudyAndBelowTheFloorOutOfThePreparationCounts
// keeps the being-prepared and skipped figures to candidates too, and shows
// the empty state when no candidate has material.
func TestStudyTodayLeavesWordsInStudyAndBelowTheFloorOutOfThePreparationCounts(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFloorTable()
	s.clock.Set(berlinTime(t, 25, 9))
	s.seedStudyProgressWord(t, "haus", "review", s.clock.Now().Add(-48*time.Hour), s.clock.Now().Add(24*time.Hour))
	s.reserveMaterial("zisterne", domain.StudyMaterialUnpreparable)
	s.reserveMaterial(belowFloorWord, domain.StudyMaterialPending)

	details := s.detailsPage("de")
	assert.NotContains(t, details, `id="study-preparation-heading"`, "only a word in study and words below the floor have material")
	assert.NotContains(t, details, `id="study-skipped"`)
	assert.NotContains(t, details, `id="study-preparing"`)
	assert.NotContains(t, details, `id="study-empty"`, "details omits an empty preparation section")

	s.reserveMaterial("warten", domain.StudyMaterialUnpreparable)
	s.reserveMaterial(aboveFloorWord, domain.StudyMaterialPending)
	details = s.detailsPage("de")
	assert.NotContains(t, details, `id="study-empty"`)
	assert.Contains(t, details, "1 word was skipped because it has no usable sentence or meaning.")
	assert.Contains(t, details, "1 more word is being prepared.")
}

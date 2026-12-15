package fixtures

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSeedChecklistScenarioKeepsTheTwoSourcesDisjoint holds the combined
// Checklist browser scenario: both sources have their seeds, their word
// identities do not overlap, and one German frequency table covers both sets.
func TestSeedChecklistScenarioKeepsTheTwoSourcesDisjoint(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	require.NoError(t, store.SeedChecklistScenario(OwnerID))

	candidates, err := store.ListStudyScreeningCandidates(ctx, OwnerID, "de")
	require.NoError(t, err)
	require.NotEmpty(t, candidates)
	signals, err := store.StudyPrimerSignals(ctx, OwnerID, "de", domain.PrimerSpanDefault)
	require.NoError(t, err)
	require.Len(t, signals.Words, len(checklistPrimerScenarioWords))

	screeningProperties := map[string]bool{}
	for _, candidate := range candidates {
		screeningProperties[candidate.CanonicalLemma] = true
	}
	for item := range signals.Words {
		assert.False(t, screeningProperties[item.CanonicalLemma], "Primer word %s is not also a Most-common word", item.CanonicalLemma)
	}
	table := store.StudyFrequencyTable("de")
	assert.InDelta(t, 4.5, table["tisch"], 1e-9, "the Most-common order stays stated")
	assert.InDelta(t, 3.4, table["garten"], 1e-9, "the Primer words have frequency evidence too")

	material, err := store.ListCurrentStudyMaterial(ctx, OwnerID, "de")
	require.NoError(t, err)
	ready := map[domain.StudyItem]bool{}
	for _, item := range material {
		if item.State == domain.StudyMaterialReady {
			ready[item.StudyItem] = true
		}
	}
	for item := range signals.Words {
		assert.True(t, ready[item], "Primer word %s has ready material", item.CanonicalLemma)
	}
}

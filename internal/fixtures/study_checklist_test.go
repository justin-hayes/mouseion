package fixtures

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSeedChecklistScenarioSeedsMostCommon holds the Checklist browser
// scenario's seed: Most common's words met in Read text with the stated
// frequency table, and no Study material seeded.
func TestSeedChecklistScenarioSeedsMostCommon(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	require.NoError(t, store.SeedChecklistScenario(OwnerID))

	candidates, err := store.ListStudyScreeningCandidates(ctx, OwnerID, "de")
	require.NoError(t, err)
	require.NotEmpty(t, candidates)
	table := store.StudyFrequencyTable("de")
	assert.InDelta(t, 4.5, table["tisch"], 1e-9, "the Most-common order stays stated")

	material, err := store.ListCurrentStudyMaterial(ctx, OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, material, "no Study material is seeded")
}

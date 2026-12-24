//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSupersedeUnintroducedStudyMaterialKeepsAWordTheLearnerStarted holds the
// conditional planning write: material of a word still unintroduced is
// superseded, while material of a word the learner started between the
// planner's progress snapshot and this write is kept for the correction check
// (spec #4401).
func TestSupersedeUnintroducedStudyMaterialKeepsAWordTheLearnerStarted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-supersede-unintroduced")
	require.NoError(t, err)

	unintroduced, created, err := store.ReserveStudyMaterial(ctx, owner.ID, domain.WordItem("de", "fort", "ADV", ""))
	require.NoError(t, err)
	require.True(t, created)
	superseded, err := store.SupersedeUnintroducedStudyMaterial(ctx, owner.ID, unintroduced)
	require.NoError(t, err)
	assert.True(t, superseded, "a word with no Study progress has its material replaced")

	started, created, err := store.ReserveStudyMaterial(ctx, owner.ID, domain.WordItem("de", "weg", "ADV", ""))
	require.NoError(t, err)
	require.True(t, created)
	due := time.Date(2026, 11, 26, 9, 0, 0, 0, domain.StudyLocation())
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_progress (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, material_id, introduced_at, learned_meaning, state, due)
VALUES ($1, 'word', 'de', 'weg', 'ADV', '', $2, $3, 'away', 'new', $3)`, owner.ID, started, due)
	require.NoError(t, err)
	superseded, err = store.SupersedeUnintroducedStudyMaterial(ctx, owner.ID, started)
	require.NoError(t, err)
	assert.False(t, superseded, "material of a word the learner started is kept")

	current, err := store.ListCurrentStudyMaterial(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, current, 1)
	assert.Equal(t, started, current[0].ID, "the started word's material stays current")
	_, err = store.SupersedeUnintroducedStudyMaterial(ctx, owner.ID, unintroduced)
	require.ErrorIs(t, err, ErrNotFound, "a replaced material is not replaced twice")
	_, err = store.SupersedeUnintroducedStudyMaterial(ctx, owner.ID, "not-a-uuid")
	require.ErrorIs(t, err, ErrNotFound, "an invalid material ID is not found")
}

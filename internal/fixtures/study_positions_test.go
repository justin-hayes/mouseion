package fixtures_test

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyMaterialPositionsAreInTheLanguagesReadText(t *testing.T) {
	store := fixtures.NewStore()
	for _, language := range []string{"de", "it"} {
		require.NoError(t, store.SeedReadyStudyMaterial(fixtures.OwnerID, language, 1))
	}

	german, err := store.ListStudyMaterialPositions(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	readText, err := store.StudyReadText(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, german, 1)
	for _, position := range german {
		assert.Equal(t, fixtures.BookID, position.BookID)
		assert.True(t, domain.InStudyReadText(readText, position.BookID, position.BookStartOffset))
	}

	italian, err := store.ListStudyMaterialPositions(t.Context(), fixtures.OwnerID, "it")
	require.NoError(t, err)
	assert.Empty(t, italian, "material borrowing another language's Book has no position in it")
}

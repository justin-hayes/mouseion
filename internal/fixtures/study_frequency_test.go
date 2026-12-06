package fixtures

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyFrequencyReadsIgnoreIdioms holds the fixture adapter to the Postgres
// reads: an Idiom has no word identity, so neither the forms nor the progress
// read asks for it.
func TestStudyFrequencyReadsIgnoreIdioms(t *testing.T) {
	t.Parallel()
	store := NewStore().WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		return domain.StudyFrequencyTable{"haus": 5.0}
	})
	idiom := domain.IdiomItem("de", "ins gras beissen")

	forms, err := store.ListStudyFrequencyForms(t.Context(), OwnerID, "de", []domain.StudyItem{idiom})
	require.NoError(t, err)
	assert.Empty(t, forms)

	inStudy, err := store.StudyWordsInStudy(t.Context(), OwnerID, "de", []domain.StudyItem{idiom})
	require.NoError(t, err)
	assert.Empty(t, inStudy)
}

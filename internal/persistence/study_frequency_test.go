package persistence

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyWordsInStudyAsksForNoIdioms holds the read to word identities: an
// Idiom has none, so a request with only Idioms never reaches the database.
func TestStudyWordsInStudyAsksForNoIdioms(t *testing.T) {
	t.Parallel()
	store := &PostgresStore{}

	inStudy, err := store.StudyWordsInStudy(t.Context(), "owner", "de", []domain.StudyItem{
		domain.IdiomItem("de", "ins gras beissen"),
	})

	require.NoError(t, err)
	assert.Empty(t, inStudy)
}

func TestStudyWordsInStudyReturnsAnEmptyMapForNoIdentities(t *testing.T) {
	t.Parallel()
	store := &PostgresStore{}

	inStudy, err := store.StudyWordsInStudy(t.Context(), "owner", "de", nil)

	require.NoError(t, err)
	assert.Empty(t, inStudy)
}

// TestStudyWaitingWordsTooRareExcludesNothingWithoutATable holds a language
// with no frequency data to its behavior: every waiting word counts.
func TestStudyWaitingWordsTooRareExcludesNothingWithoutATable(t *testing.T) {
	t.Parallel()
	store := &PostgresStore{}

	tooRare, err := store.studyWaitingWordsTooRare(t.Context(), "owner", "la", nil, "")

	require.NoError(t, err)
	assert.False(t, tooRare(domain.WordItem("la", "amo", "VERB", "")))
}

// TestStudyWaitingWordsTooRareExcludesNothingWhenNoWordWaits keeps the batched
// forms read off the database when no word waits on the evidence.
func TestStudyWaitingWordsTooRareExcludesNothingWhenNoWordWaits(t *testing.T) {
	t.Parallel()
	store := (&PostgresStore{}).WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		if language == "de" {
			return domain.StudyFrequencyTable{"haus": 5.0}
		}
		return nil
	})

	tooRare, err := store.studyWaitingWordsTooRare(t.Context(), "owner", "de", nil, "")

	require.NoError(t, err)
	assert.False(t, tooRare(domain.WordItem("de", "haus", "NOUN", "")))
}

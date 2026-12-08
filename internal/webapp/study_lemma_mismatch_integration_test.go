//go:build integration

package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// When the provider reports that a word's first sentence uses a different
// lexeme, preparation tries the word's next sentence instead of making the word
// unpreparable, and remembers the rejected sentence (issue #2723).
func TestStudyPreparesAWordFromItsSecondSentenceAfterALemmaMismatch(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.provider.mismatch("haus", 1)
	book := s.prepared()

	material := s.currentMaterialByLemma("haus")
	rejected, err := s.store.ListStudyLemmaMismatches(s.ctx, s.owner.ID, material.StudyItem)
	require.NoError(t, err)
	require.Len(t, rejected, 1)

	t.Run("the first sentence is rejected and the second prepared", func(t *testing.T) {
		require.Equal(t, 2, s.provider.contextualRequests("haus"))
		require.Equal(t, material.BookID, rejected[0].BookID)
		require.Equal(t, material.AnalysisRunID, rejected[0].AnalysisRunID)
		require.NotEqual(t, rejected[0].SentenceOrdinal, material.SentenceOrdinal)
	})
	t.Run("no word is unpreparable", func(t *testing.T) {
		require.Zero(t, s.counts().Unpreparable)
	})
	t.Run("the identity is unchanged and nothing is reported", func(t *testing.T) {
		require.Equal(t, domain.WordItem("de", "haus", "NOUN", ""), material.StudyItem)
		require.Empty(t, s.openReports())
	})
	t.Run("recording the rejection again changes nothing", func(t *testing.T) {
		require.NoError(t, s.store.RecordStudyLemmaMismatch(s.ctx, s.owner.ID, material.StudyItem, rejected[0]))
		again, err := s.store.ListStudyLemmaMismatches(s.ctx, s.owner.ID, material.StudyItem)
		require.NoError(t, err)
		require.Equal(t, rejected, again)
	})

	// An Analysis update publishes a new run: the rejection is not carried to
	// it, so its sentence may be asked again.
	s.republish(book.ID, "haus")
	afterUpdate, err := s.store.ListStudyLemmaMismatches(s.ctx, s.owner.ID, material.StudyItem)
	require.NoError(t, err)
	require.Empty(t, afterUpdate)
}

// A word whose every sentence is rejected is unpreparable, as a single
// rejection made it before.
func TestStudyWordIsUnpreparableWhenEverySentenceIsALemmaMismatch(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.provider.mismatch("buch", 10)
	s.prepared()

	t.Run("each sentence is asked once and remembered", func(t *testing.T) {
		require.Equal(t, 2, s.provider.contextualRequests("buch"))
		rejected, err := s.store.ListStudyLemmaMismatches(s.ctx, s.owner.ID, domain.WordItem("de", "buch", "NOUN", ""))
		require.NoError(t, err)
		require.Len(t, rejected, 2)
	})
	t.Run("the word is unpreparable", func(t *testing.T) {
		require.Equal(t, 1, s.counts().Unpreparable)
	})
	t.Run("another word is still prepared", func(t *testing.T) {
		s.currentMaterialByLemma("haus")
	})
}

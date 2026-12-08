//go:build integration

package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// When the provider reports that a word's first sentence uses a different
// lexeme, preparation tries the word's next sentence instead of making the word
// unpreparable, and remembers the rejected sentence (issue #2723).
func TestStudyPreparesAWordFromItsSecondSentenceAfterALemmaMismatch(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.provider.mismatch("haus", 1)
	s.prepared()

	material := s.currentMaterialByLemma("haus")
	assert.Equal(t, 2, s.provider.contextualRequests("haus"), "the first sentence is rejected, the second is prepared")
	rejected, err := s.store.ListStudyLemmaMismatches(s.ctx, s.owner.ID, material.StudyItem)
	require.NoError(t, err)
	require.Len(t, rejected, 1)
	assert.Equal(t, material.BookID, rejected[0].BookID)
	assert.Equal(t, material.AnalysisRunID, rejected[0].AnalysisRunID)
	assert.NotEqual(t, rejected[0].SentenceOrdinal, material.SentenceOrdinal, "the word is prepared from another sentence")
	assert.Zero(t, s.counts().Unpreparable, "no word is unpreparable")

	// The rejection is evidence for preparation only: the word is offered as
	// any other, with no occurrence flagged and its identity unchanged.
	assert.Equal(t, domain.WordItem("de", "haus", "NOUN", ""), material.StudyItem)
	assert.Empty(t, s.openReports())

	// Recording it again is harmless.
	require.NoError(t, s.store.RecordStudyLemmaMismatch(s.ctx, s.owner.ID, material.StudyItem, rejected[0]))
	again, err := s.store.ListStudyLemmaMismatches(s.ctx, s.owner.ID, material.StudyItem)
	require.NoError(t, err)
	assert.Equal(t, rejected, again)
}

// A word whose every sentence is rejected is unpreparable, as a single
// rejection made it before.
func TestStudyWordIsUnpreparableWhenEverySentenceIsALemmaMismatch(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.provider.mismatch("buch", 10)
	s.prepared()

	assert.Equal(t, 2, s.provider.contextualRequests("buch"), "each of the word's two sentences is asked once")
	rejected, err := s.store.ListStudyLemmaMismatches(s.ctx, s.owner.ID, domain.WordItem("de", "buch", "NOUN", ""))
	require.NoError(t, err)
	assert.Len(t, rejected, 2)
	assert.Equal(t, 1, s.counts().Unpreparable)
	s.currentMaterialByLemma("haus")
}

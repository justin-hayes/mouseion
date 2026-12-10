//go:build integration

package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// materialByLemma is each current material of the German learner, by lemma.
func (s *studyHarness) materialByLemma() map[string]domain.StudyMaterial {
	s.t.Helper()
	material, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	byLemma := make(map[string]domain.StudyMaterial, len(material))
	for _, item := range material {
		byLemma[item.CanonicalLemma] = item
	}
	return byLemma
}

// A To Read Book with no counting Read span has no Read text, so its word is
// not offered; a new counting span covering its sentence makes the word
// available even though the Book is still To Read (spec #3349).
func TestStudyWaitsForAWordInAToReadBookWithNoReadTextUntilASpanCoversIt(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("toread", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.clearBookReadText(t, book)
	s.startStudy()

	waiting := s.materialByLemma()["haus"]
	require.Equal(t, domain.StudyMaterialPending, waiting.State, "the word waits for a read sentence")
	require.Empty(t, waiting.OmissionReason, "a Book with no Read text does not make the word unpreparable")
	assert.NotContains(t, s.nextBatch(t), "haus", "a word outside Read text is not offered")

	// A counting span covers the sentence. A new span is new reading evidence,
	// so the next plan tries the word again.
	s.readWholeBook(t, book)
	s.prepare("de")

	require.Equal(t, domain.StudyMaterialReady, s.materialByLemma()["haus"].State,
		"the word is prepared once its sentence is read")
	assert.Equal(t, int64(0), s.materialByLemma()["haus"].SentenceOrdinal)
	assert.Contains(t, s.nextBatch(t), "haus", "the word is offered once its sentence is read")
}

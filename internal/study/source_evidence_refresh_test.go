package study

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSourceEvidenceRefreshKeepsItsCitedSenses holds that a source-evidence
// word's refresh prepares from the occurrence it was pinned to, and still
// records the cited dictionary sense with its pin (ADR 0154, ADR 0138).
func TestSourceEvidenceRefreshKeepsItsCitedSenses(t *testing.T) {
	f := latinFixture(t, enrichment.EntryEvidenceID("n10", "n10.0"))
	const whole = "Dico te amare patriam tuam et omnes cives tuos."
	pinned := domain.ConcordanceResultOccurrence{
		Surface: "dico", CanonicalLemma: "dico", EffectiveLemma: "dico", UPOS: "VERB", SentenceText: whole,
		BookID: otherBook, AnalysisRunID: "run-" + otherBook, CorpusID: "corpus-" + otherBook,
		SentenceOrdinal: 1, BookStartOffset: 100,
	}
	f.store.pinned = pinned
	f.store.occurrences = []domain.ConcordanceResultOccurrence{pinned}
	f.store.material = domain.StudyMaterial{
		ID: "m2", Language: "la", CanonicalLemma: "dico", UPOS: "VERB", State: domain.StudyMaterialPending,
		RefreshOfID: "m1", BookID: pinned.BookID, AnalysisRunID: pinned.AnalysisRunID, CorpusID: pinned.CorpusID,
		SentenceOrdinal: pinned.SentenceOrdinal, TokenOrdinal: pinned.TokenOrdinal,
	}

	require.NoError(t, work(f.worker))
	require.NotNil(t, f.store.ready, "omission %q", f.store.unpreparable)
	assert.Equal(t, whole, f.store.ready.Sentence, "the pinned occurrence's current sentence is used")
	assert.Equal(t, domain.StudyCitations{SenseIDs: []string{"n10.0"}, EntryIDs: []string{"n10"}, DictionaryPin: "ls-pin-1"}, f.store.ready.Cited)
}

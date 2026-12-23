package study

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const clitic = "Mario non vuole dirglielo domani mattina presto."

func cliticSpan(start, end uint64) analyzer.SourceLocation {
	return analyzer.SourceLocation{StartOffset: start, EndOffset: end}
}

// cliticStore holds one Italian sentence whose word dire sits inside the
// Multiword token dirglielo: every word of the token carries its span.
func cliticStore() *fakeStore {
	word := func(surface string, span analyzer.SourceLocation) analyzer.Token {
		return analyzer.Token{Surface: surface, Location: span}
	}
	whole := cliticSpan(16, 25)
	tokens := []analyzer.Token{
		word("Mario", cliticSpan(0, 5)), word("non", cliticSpan(6, 9)), word("vuole", cliticSpan(10, 15)),
		word("dire", whole), word("gli", whole), word("lo", whole),
		word("domani", cliticSpan(26, 32)), word("mattina", cliticSpan(33, 40)), word("presto", cliticSpan(41, 47)), word(".", cliticSpan(47, 48)),
	}
	tokens[2].UPOS = "VERB"
	tokens[2].Dependency = "root"
	tokens[2].Head = 2
	tokens[2].Morphology = map[string]string{"VerbForm": "Fin", "Person": "3"}
	return &fakeStore{
		occurrences: []domain.ConcordanceResultOccurrence{{
			Surface: "dire", CanonicalLemma: "dire", EffectiveLemma: "dire", UPOS: "VERB", SentenceText: clitic, TokenOrdinal: 3,
			BookID: readingBook, AnalysisRunID: "run", CorpusID: "corpus", SentenceOrdinal: 1, BookStartOffset: 100,
		}},
		tokens:     map[int64][]analyzer.Token{1: tokens},
		multiwords: map[int64][]analyzer.MultiwordToken{1: {{FirstWord: 3, LastWord: 5, WrittenForm: "dirglielo", Location: whole}}},
	}
}

func TestWorkAcceptsASentenceWhoseTargetSitsInAMultiwordTokenAndKeepsTheWordAsTarget(t *testing.T) {
	store := cliticStore()
	enricher := &fakeEnricher{meaning: resolved()}
	worker := newWorker(store, enricher)
	store.material.Language, store.material.CanonicalLemma, store.material.UPOS = "it", "dire", "VERB"
	require.NoError(t, work(worker))

	require.NotNil(t, store.ready, "the sentence is no longer rejected for a missing target")
	assert.Equal(t, clitic, store.ready.Sentence)
	assert.Equal(t, "dire", store.ready.TargetWord, "the target stays the word; the card bolds the written form from the sentence")
	require.Len(t, enricher.requests, 1)
	assert.Equal(t, "dire", enricher.requests[0].TargetWord, "enrichment receives the word, not the written form")
	assert.Equal(t, int64(3), store.ready.TokenOrdinal)
}

func TestWorkRejectsAMultiwordSentenceWithoutMultiwordData(t *testing.T) {
	store := cliticStore()
	store.multiwords = nil
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})
	store.material.Language, store.material.CanonicalLemma, store.material.UPOS = "it", "dire", "VERB"
	require.NoError(t, work(worker))

	assert.Nil(t, store.ready, "a sentence analysed before Multiword tokens were stored keeps its old rejection")
	assert.Equal(t, domain.StudyOmissionSentenceQuality, store.unpreparable)
}

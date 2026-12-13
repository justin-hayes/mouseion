package study

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// separableTokens are the tokens of "Mario steht jeden Morgen sehr gern um sechs Uhr auf.":
// the particle auf (9) is headed by the verb steht (1).
func separableTokens() []analyzer.Token {
	word := func(surface string, start, end uint64, dependency string, head uint32) analyzer.Token {
		return analyzer.Token{Surface: surface, Dependency: dependency, Head: head, Location: analyzer.SourceLocation{StartOffset: start, EndOffset: end}}
	}
	tokens := []analyzer.Token{
		word("Mario", 0, 5, "nsubj", 1), word("steht", 6, 11, "root", 1), word("jeden", 12, 17, "det", 3),
		word("Morgen", 18, 24, "obl", 1), word("sehr", 25, 29, "advmod", 5), word("gern", 30, 34, "advmod", 1),
		word("um", 35, 37, "case", 8), word("sechs", 38, 43, "nummod", 8), word("Uhr", 44, 47, "obl", 1),
		word("auf", 48, 51, domain.SeparablePrefixDependency, 1), word(".", 51, 52, "punct", 1),
	}
	// The finite verb and its subject, which the German sentence gate requires.
	tokens[0].UPOS, tokens[0].CanonicalLemma = "PROPN", "Mario"
	tokens[1].UPOS, tokens[1].CanonicalLemma, tokens[1].Morphology = "VERB", "aufstehen", map[string]string{"VerbForm": "Fin", "Mood": "Ind", "Tense": "Pres", "Number": "Sing", "Person": "3"}
	tokens[9].UPOS, tokens[9].CanonicalLemma = "ADP", "auf"
	return tokens
}

// separableIdentity is a German separable verb's word identity.
func separableIdentity() domain.StudyItem {
	return domain.WordItem("de", "aufstehen", domain.UPOSVerb, "")
}

func TestSeparableMarksAreTheVerbAndEachOfItsParticles(t *testing.T) {
	t.Parallel()
	tokens := separableTokens()
	assert.Equal(t, []int{1, 9}, componentMarks(separableIdentity(), tokens, nil, 1), "the observed verb form and its particle, in sentence order")

	t.Run("a particle before its verb is marked in sentence order", func(t *testing.T) {
		t.Parallel()
		// Ich kam nicht umhin: umhin (3) is headed by kam (1).
		tokens := []analyzer.Token{
			{Surface: "Ich", Dependency: "nsubj", Head: 1},
			{Surface: "kam", Dependency: "root", Head: 1},
			{Surface: "nicht", Dependency: "advmod", Head: 1},
			{Surface: "umhin", Dependency: domain.SeparablePrefixDependency, Head: 1},
		}
		assert.Equal(t, []int{1, 3}, componentMarks(separableIdentity(), tokens, nil, 1))
		tokens[3], tokens[2] = tokens[2], tokens[3]
		tokens[2].Head = 1
		assert.Equal(t, []int{1, 2}, componentMarks(separableIdentity(), tokens, nil, 1))
	})
	t.Run("a verb with two particles marks both", func(t *testing.T) {
		t.Parallel()
		tokens := []analyzer.Token{
			{Surface: "ab", Dependency: domain.SeparablePrefixDependency, Head: 1},
			{Surface: "geht", Dependency: "root", Head: 1},
			{Surface: "los", Dependency: domain.SeparablePrefixDependency, Head: 1},
		}
		assert.Equal(t, []int{0, 1, 2}, componentMarks(separableIdentity(), tokens, nil, 1))
	})
	t.Run("a joined form has no particle token", func(t *testing.T) {
		t.Parallel()
		tokens := []analyzer.Token{{Surface: "Er", Dependency: "nsubj", Head: 2}, {Surface: "ist", Dependency: "aux", Head: 2}, {Surface: "aufgestanden", Dependency: "root", Head: 2}}
		assert.Nil(t, componentMarks(separableIdentity(), tokens, nil, 2))
	})
	t.Run("a non-separable verb and a particle's own ordinal have no marks", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, componentMarks(separableIdentity(), tokens, nil, 0))
		assert.Nil(t, componentMarks(separableIdentity(), tokens, nil, 9), "a particle is not a verb")
		assert.Nil(t, componentMarks(separableIdentity(), tokens, nil, 99))
		assert.Nil(t, componentMarks(separableIdentity(), tokens, nil, -1))
	})
}

func separableStore(sentenceTokens []analyzer.Token) *fakeStore {
	return &fakeStore{
		occurrences: []domain.ConcordanceResultOccurrence{{
			Surface: "steht", CanonicalLemma: "aufstehen", EffectiveLemma: "aufstehen", UPOS: "VERB", SentenceText: "Mario steht jeden Morgen sehr gern um sechs Uhr auf.", TokenOrdinal: 1,
			BookID: readingBook, AnalysisRunID: "run", CorpusID: "corpus", SentenceOrdinal: 1, BookStartOffset: 100,
		}},
		tokens: map[int64][]analyzer.Token{1: sentenceTokens},
	}
}

func TestWorkStoresASeparableVerbsParticleWithItsMaterial(t *testing.T) {
	store := separableStore(separableTokens())
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})
	store.material.Language, store.material.CanonicalLemma, store.material.UPOS = "de", "aufstehen", "VERB"
	require.NoError(t, work(worker))

	require.NotNil(t, store.ready, store.unpreparable)
	assert.Equal(t, int64(1), store.ready.TokenOrdinal, "the target stays the verb")
	assert.Equal(t, "steht", store.ready.TargetWord)
	assert.Equal(t, []int{1, 9}, store.ready.MatchedTokenOrdinals, "the verb and its particle, decided at preparation time")
}

func TestWorkStoresNoMarksForAWordWithoutAParticle(t *testing.T) {
	tokens := separableTokens()
	tokens[9].Dependency = "advmod"
	store := separableStore(tokens)
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})
	store.material.Language, store.material.CanonicalLemma, store.material.UPOS = "de", "stehen", "VERB"
	require.NoError(t, work(worker))

	require.NotNil(t, store.ready)
	assert.Empty(t, store.ready.MatchedTokenOrdinals, "the verb keeps its single-span highlight")
}

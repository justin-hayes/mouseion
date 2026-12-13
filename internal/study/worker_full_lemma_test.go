package study

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// italianWord is one token of an Italian sentence: the fields the card marks
// read.
func italianWord(surface, lemma string, upos domain.UPOS, dependency string, head uint32) analyzer.Token {
	return analyzer.Token{Surface: surface, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: head}
}

func italianIdentity(lemma string) domain.StudyItem {
	return domain.WordItem("it", lemma, domain.UPOSVerb, "")
}

// TestItalianFullLemmaMarksEveryComponent pins ADR 0186 §7: a Full lemma's card
// marks the verb and each clitic written as its own token, before the verb or
// apart from it; a clitic written on the verb is covered by the written form the
// card bolds as a whole. A base verb keeps its single span. Only the clitic
// relations (obj, iobj and any expl subtype) are components; a stressed
// pronoun in an oblique relation is not.
func TestItalianFullLemmaMarksEveryComponent(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		lemma      string
		tokens     []analyzer.Token
		multiwords []analyzer.MultiwordToken
		verb       int
		want       []int
	}{
		"proclitic": {
			lemma: "farcela",
			// Ce l'ho fatta: ce and l' are separate tokens headed by fatta.
			tokens: []analyzer.Token{
				italianWord("ce", "ce", domain.UPOSPronoun, "expl", 3),
				italianWord("l'", "lo", domain.UPOSPronoun, "obj", 3),
				italianWord("ho", "avere", domain.UPOSAuxiliaryVerb, "aux", 3),
				italianWord("fatta", "farcela", domain.UPOSVerb, "root", 3),
			},
			verb: 3,
			want: []int{0, 1, 3},
		},
		"enclitic": {
			lemma: "prendersela",
			// prendertela: the Multiword split leaves the clitics as tokens,
			// and the written form the card bolds already covers them.
			tokens: []analyzer.Token{
				italianWord("prender", "prendersela", domain.UPOSVerb, "root", 0),
				italianWord("te", "te", domain.UPOSPronoun, "expl", 0),
				italianWord("la", "la", domain.UPOSPronoun, "obj", 0),
			},
			multiwords: []analyzer.MultiwordToken{{FirstWord: 0, LastWord: 2, WrittenForm: "prendertela"}},
			verb:       0,
		},
		"separated clitic": {
			lemma: "entrarci",
			tokens: []analyzer.Token{
				italianWord("c'", "ci", domain.UPOSPronoun, "expl", 1),
				italianWord("entra", "entrarci", domain.UPOSVerb, "advcl", 1),
			},
			verb: 1,
			want: []int{0, 1},
		},
		"an expl subtype is also a clitic": {
			lemma: "pentirsi",
			tokens: []analyzer.Token{
				italianWord("si", "si", domain.UPOSPronoun, "expl:pv", 1),
				italianWord("pente", "pentirsi", domain.UPOSVerb, "root", 1),
			},
			verb: 1,
			want: []int{0, 1},
		},
		"inherently pronominal": {
			lemma: "pentirsi",
			tokens: []analyzer.Token{
				italianWord("Si", "si", domain.UPOSPronoun, "expl", 2),
				italianWord("è", "essere", domain.UPOSAuxiliaryVerb, "aux", 2),
				italianWord("pentito", "pentirsi", domain.UPOSVerb, "root", 2),
			},
			verb: 2,
			want: []int{0, 2},
		},
		"a base verb keeps its single span": {
			lemma: "prendere",
			tokens: []analyzer.Token{
				italianWord("la", "la", domain.UPOSPronoun, "obj", 1),
				italianWord("prende", "prendere", domain.UPOSVerb, "root", 1),
			},
			verb: 1,
		},
		"an oblique pronoun is not a clitic component": {
			lemma: "avercela",
			tokens: []analyzer.Token{
				italianWord("me", "me", domain.UPOSPronoun, "obl", 1),
				italianWord("ha", "avercela", domain.UPOSVerb, "root", 1),
			},
			verb: 1,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, componentMarks(italianIdentity(test.lemma), test.tokens, test.multiwords, int64(test.verb)))
		})
	}

	t.Run("guards", func(t *testing.T) {
		t.Parallel()
		tokens := []analyzer.Token{
			italianWord("ce", "ce", domain.UPOSPronoun, "expl", 1),
			italianWord("fatta", "farcela", domain.UPOSVerb, "root", 1),
		}
		assert.Nil(t, componentMarks(italianIdentity("farcela"), tokens, nil, -1))
		assert.Nil(t, componentMarks(italianIdentity("farcela"), tokens, nil, 9))
		assert.Nil(t, componentMarks(domain.WordItem("de", "farcela", domain.UPOSVerb, ""), tokens, nil, 1), "the list is Italian only")
	})
}

// TestWorkStoresAnItalianFullLemmasComponents is the card seam: preparing a
// farcela word records the verb and its clitics as the tokens the card marks.
func TestWorkStoresAnItalianFullLemmasComponents(t *testing.T) {
	t.Parallel()
	store := farcelaStore()
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})
	store.material.Language, store.material.CanonicalLemma, store.material.UPOS = "it", "farcela", "VERB"
	require.NoError(t, work(worker))

	require.NotNil(t, store.ready, store.unpreparable)
	assert.Equal(t, int64(9), store.ready.TokenOrdinal, "the target stays the verb")
	assert.Equal(t, []int{6, 7, 9}, store.ready.MatchedTokenOrdinals, "the verb and both proclitics, in sentence order")
}

// lemmaDictionary answers a lookup from its entries, keyed by canonical lemma,
// and records every request so a test can pin which headwords were asked.
type lemmaDictionary struct {
	entries  map[string]enrichment.LexicalEntry
	requests []enrichment.LexicalLookupRequest
}

func (d *lemmaDictionary) Name() string    { return "fixture" }
func (d *lemmaDictionary) Version() string { return "fixture-v1" }
func (d *lemmaDictionary) Lookup(_ context.Context, request enrichment.LexicalLookupRequest) (enrichment.LexicalEntry, bool, error) {
	d.requests = append(d.requests, request)
	entry, found := d.entries[request.CanonicalLemma]
	return entry, found, nil
}

// TestItalianFullLemmaCardLooksUpItsOwnHeadword pins ADR 0186 §7's first
// acceptance criterion: a farcela card's Gloss request carries farcela's
// dictionary senses, looked up under farcela, and never fare's.
func TestItalianFullLemmaCardLooksUpItsOwnHeadword(t *testing.T) {
	t.Parallel()
	farcelaSenses := []enrichment.LexicalSense{{EvidenceID: "farcela-1", Gloss: "to manage"}}
	dictionary := &lemmaDictionary{entries: map[string]enrichment.LexicalEntry{
		"farcela": {CandidateSenses: farcelaSenses},
		"fare":    {CandidateSenses: []enrichment.LexicalSense{{EvidenceID: "fare-1", Gloss: "to do"}}},
	}}
	store := farcelaStore()
	enricher := &fakeEnricher{meaning: resolved()}
	worker := newWorker(store, enricher)
	worker.Dictionary = dictionary
	store.material.Language, store.material.CanonicalLemma, store.material.UPOS = "it", "farcela", "VERB"
	require.NoError(t, work(worker))

	require.NotNil(t, store.ready)
	require.Len(t, dictionary.requests, 1, "one lookup, under the Full lemma")
	assert.Equal(t, "farcela", dictionary.requests[0].CanonicalLemma)
	require.Len(t, enricher.requests, 1)
	assert.Equal(t, farcelaSenses, enricher.requests[0].CandidateSenses, "the card's Gloss cites farcela's senses")
}

// TestItalianFullLemmaWithoutADictionaryEntryGetsAContextualGloss pins the
// missing-entry path: the word is prepared with the contextual Gloss, and the
// base verb's senses are never requested.
func TestItalianFullLemmaWithoutADictionaryEntryGetsAContextualGloss(t *testing.T) {
	t.Parallel()
	dictionary := &lemmaDictionary{entries: map[string]enrichment.LexicalEntry{
		"fare": {CandidateSenses: []enrichment.LexicalSense{{EvidenceID: "fare-1", Gloss: "to do"}}},
	}}
	store := farcelaStore()
	enricher := &fakeEnricher{meaning: enrichment.ContextualMeaning{Gloss: "to manage it", SentenceTranslation: "I did it."}}
	worker := newWorker(store, enricher)
	worker.Dictionary = dictionary
	store.material.Language, store.material.CanonicalLemma, store.material.UPOS = "it", "farcela", "VERB"
	require.NoError(t, work(worker))

	require.NotNil(t, store.ready, "a missing entry never blocks the word")
	assert.Equal(t, "to manage it", store.ready.Gloss, "the contextual Gloss is used")
	require.Len(t, dictionary.requests, 1, "the base verb is never consulted")
	assert.Equal(t, "farcela", dictionary.requests[0].CanonicalLemma)
	require.Len(t, enricher.requests, 1)
	assert.Empty(t, enricher.requests[0].CandidateSenses, "the base verb's senses never appear")
}

// farcelaStore holds one Italian occurrence of fatta with its Full lemma.
func farcelaStore() *fakeStore {
	return &fakeStore{
		occurrences: []domain.ConcordanceResultOccurrence{{
			Surface: "fatta", CanonicalLemma: "farcela", EffectiveLemma: "farcela", UPOS: "VERB",
			SentenceText: farcelaText, TokenOrdinal: 9,
			BookID: readingBook, AnalysisRunID: "run", CorpusID: "corpus", SentenceOrdinal: 1, BookStartOffset: 100,
		}},
		tokens: map[int64][]analyzer.Token{1: farcelaTokens()},
	}
}

const farcelaText = "Dopo tre tentativi falliti, finalmente ce l'ho fatta a superare l'esame."

// farcelaTokens are the analysed tokens of farcelaText, the golden corpus's
// proc-01 sentence: fatta (9) carries the Full lemma and ce (6) and l' (7) are
// its clitics.
func farcelaTokens() []analyzer.Token {
	word := func(surface, lemma string, upos domain.UPOS, dependency string, head uint32, start, end uint64) analyzer.Token {
		return analyzer.Token{
			Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: head,
			Location: analyzer.SourceLocation{StartOffset: start, EndOffset: end},
		}
	}
	return []analyzer.Token{
		word("Dopo", "dopo", "ADP", "case", 2, 0, 4),
		word("tre", "tre", "NUM", "nummod", 2, 5, 8),
		word("tentativi", "tentativo", "NOUN", "obl", 9, 9, 18),
		word("falliti", "fallito", "ADJ", "amod", 2, 19, 26),
		word(",", ",", "PUNCT", "punct", 2, 26, 27),
		word("finalmente", "finalmente", "ADV", "advmod", 9, 28, 38),
		word("ce", "ce", "PRON", "expl", 9, 39, 41),
		word("l'", "lo", "PRON", "obj", 9, 42, 44),
		// The finite auxiliary carries the Person the Italian sentence gate reads
		// its subject agreement from; fatta is the participle at the root.
		{Surface: "ho", RawLemma: "avere", CanonicalLemma: "avere", UPOS: "AUX", Dependency: "aux", Head: 9, Location: analyzer.SourceLocation{StartOffset: 44, EndOffset: 46}, Morphology: map[string]string{"VerbForm": "Fin", "Person": "1", "Number": "Sing"}},
		{Surface: "fatta", RawLemma: "fare", CanonicalLemma: "farcela", UPOS: "VERB", Dependency: "root", Head: 9, Location: analyzer.SourceLocation{StartOffset: 47, EndOffset: 52}, Morphology: map[string]string{"VerbForm": "Part", "Gender": "Fem", "Number": "Sing"}},
		word("a", "a", "ADP", "mark", 11, 53, 54),
		word("superare", "superare", "VERB", "xcomp", 9, 55, 63),
		word("l'", "il", "DET", "det", 13, 64, 66),
		word("esame", "esame", "NOUN", "obj", 11, 66, 71),
		word(".", ".", "PUNCT", "punct", 9, 71, 72),
	}
}

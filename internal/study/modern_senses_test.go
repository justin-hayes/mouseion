package study

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeDictionary answers every lookup with one entry, recording the requests.
type fakeDictionary struct {
	entry    enrichment.LexicalEntry
	found    bool
	err      error
	requests []enrichment.LexicalLookupRequest
}

func (d *fakeDictionary) Name() string    { return "fake" }
func (d *fakeDictionary) Version() string { return "1" }
func (d *fakeDictionary) Lookup(_ context.Context, request enrichment.LexicalLookupRequest) (enrichment.LexicalEntry, bool, error) {
	d.requests = append(d.requests, request)
	return d.entry, d.found, d.err
}

func senseList(n int) []enrichment.LexicalSense {
	senses := make([]enrichment.LexicalSense, n)
	for i := range senses {
		senses[i] = enrichment.LexicalSense{EvidenceID: "e" + strconv.Itoa(i), Gloss: "gloss " + strconv.Itoa(i)}
	}
	return senses
}

func modernWorker(dictionary enrichment.LexicalProvider) (*MaterialWorker, *fakeStore, *fakeEnricher) {
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{occurrence(otherBook, goodText, 1)}}
	enricher := &fakeEnricher{meaning: resolved()}
	worker := newWorker(store, enricher)
	worker.Dictionary = dictionary
	return worker, store, enricher
}

func TestModernWordRequestCarriesDictionarySenses(t *testing.T) {
	dictionary := &fakeDictionary{found: true, entry: enrichment.LexicalEntry{CandidateSenses: senseList(3)}}
	worker, store, enricher := modernWorker(dictionary)

	require.NoError(t, work(worker))

	t.Run("material is ready", func(t *testing.T) {
		require.NotNil(t, store.ready)
	})
	t.Run("request carries senses in dictionary order", func(t *testing.T) {
		require.Len(t, enricher.requests, 1)
		assert.Equal(t, senseList(3), enricher.requests[0].CandidateSenses)
	})
	t.Run("lookup uses the Forms line inputs", func(t *testing.T) {
		require.Len(t, dictionary.requests, 1)
		assert.Equal(t, enrichment.LexicalLookupRequest{
			Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", TargetWord: "Haus", RepresentativeSentence: goodText,
		}, dictionary.requests[0])
	})
}

func TestModernWordSensesAreCapped(t *testing.T) {
	dictionary := &fakeDictionary{found: true, entry: enrichment.LexicalEntry{CandidateSenses: senseList(enrichment.DefaultMaxCandidateSenses + 5)}}
	worker, _, enricher := modernWorker(dictionary)

	require.NoError(t, work(worker))

	require.Len(t, enricher.requests, 1)
	assert.Equal(t, senseList(enrichment.DefaultMaxCandidateSenses), enricher.requests[0].CandidateSenses)
}

func TestModernWordWithoutSensesIsStillPrepared(t *testing.T) {
	tests := map[string]enrichment.LexicalProvider{
		"no dictionary":  nil,
		"no entry":       &fakeDictionary{},
		"failed lookup":  &fakeDictionary{err: errors.New("index unavailable")},
		"entry no sense": &fakeDictionary{found: true},
	}
	for name, dictionary := range tests {
		t.Run(name, func(t *testing.T) {
			worker, store, enricher := modernWorker(dictionary)

			require.NoError(t, work(worker))

			t.Run("material is ready", func(t *testing.T) {
				require.NotNil(t, store.ready, "the word is never held on the lookup")
			})
			t.Run("request has no senses", func(t *testing.T) {
				require.Len(t, enricher.requests, 1)
				assert.Empty(t, enricher.requests[0].CandidateSenses)
			})
		})
	}
}

func TestModernWordCitingNothingStaysReady(t *testing.T) {
	dictionary := &fakeDictionary{found: true, entry: enrichment.LexicalEntry{CandidateSenses: senseList(2)}}
	worker, store, _ := modernWorker(dictionary)

	require.NoError(t, work(worker))

	require.NotNil(t, store.ready)
	assert.Empty(t, store.ready.Cited.SenseIDs, "no citations are stored for modern-language material")
}

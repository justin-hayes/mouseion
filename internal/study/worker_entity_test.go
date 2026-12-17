package study

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWorkRejectsASentenceWhoseTargetIsInsideANamedEntity makes the first
// occurrence's target a word inside an entity and leaves the second outside:
// the search reads past it and prepares the second sentence (ADR 0148
// decision 5).
func TestWorkRejectsASentenceWhoseTargetIsInsideANamedEntity(t *testing.T) {
	for _, entityType := range []string{
		analyzer.NamedEntityPerson, analyzer.NamedEntityPlace,
		analyzer.NamedEntityOrganisation, analyzer.NamedEntityOther,
	} {
		t.Run(entityType, func(t *testing.T) {
			store := &fakeStore{}
			addSentence(store, 1, "mit")
			outside := addSentence(store, 2, "auf")
			store.entities = map[int64][]analyzer.NamedEntity{1: {{FirstWord: 4, LastWord: 5, Type: entityType}}}
			worker := newWorker(store, &fakeEnricher{meaning: resolved()})

			require.NoError(t, work(worker))
			require.NotNil(t, store.ready, "the sentence outside the entity is usable")
			assert.Equal(t, outside, store.ready.Sentence, "the target inside the entity is never chosen")
		})
	}
}

// The card anchors on its own occurrence, not the first text match of the
// target, so a name elsewhere in the sentence that shares the target's surface
// no longer vetoes a scored occurrence outside every entity (ADR 0198
// decision 7: ADR 0148 decision 5's first-match veto is retired).
func TestWorkAcceptsASentenceWhenAnotherWordWithTheTargetSurfaceIsInsideANamedEntity(t *testing.T) {
	store := &fakeStore{}
	first := testutil.GatePassingSentence("de", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"})
	first.Text = strings.Replace(first.Text, "Anna", "Haus", 1)
	first.Text = strings.Replace(first.Text, "haus", "Haus", 1)
	first.Tokens[0].Surface, first.Tokens[0].RawLemma, first.Tokens[0].CanonicalLemma, first.Tokens[0].UPOS = "Haus", "haus", "haus", "NOUN"
	first.Tokens[len(first.Tokens)-1].Surface = "Haus"
	chosen := occurrence(otherBook, first.Text, 1)
	chosen.Surface, chosen.TokenOrdinal = "Haus", int64(len(first.Tokens)-1)
	store.occurrences = append(store.occurrences, chosen)
	store.tokens = map[int64][]analyzer.Token{1: first.Tokens}
	store.entities = map[int64][]analyzer.NamedEntity{1: {{FirstWord: 0, LastWord: 0, Type: analyzer.NamedEntityPlace}}}
	addSentence(store, 2, "auf")
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})

	require.NoError(t, work(worker))
	require.NotNil(t, store.ready)
	assert.Equal(t, first.Text, store.ready.Sentence, "the scored occurrence outside the entity is accepted despite the earlier name")
}

// The card bolds the first match of the target. A later name that shares the
// surface does not veto a safe first anchor (ADR 0148 decision 5).
func TestWorkAcceptsASentenceWhenOnlyALaterNameSharesTheTargetSurface(t *testing.T) {
	store := &fakeStore{}
	first := testutil.GatePassingSentence("de", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"})
	first.Text = strings.Replace(first.Text, "Anna", "Haus", 1)
	first.Text = strings.Replace(first.Text, "haus", "Haus", 1)
	first.Tokens[0].Surface, first.Tokens[0].RawLemma, first.Tokens[0].CanonicalLemma, first.Tokens[0].UPOS = "Haus", "haus", "haus", "NOUN"
	first.Tokens[len(first.Tokens)-1].Surface = "Haus"
	chosen := occurrence(otherBook, first.Text, 1)
	chosen.Surface, chosen.TokenOrdinal = "Haus", 0
	store.occurrences = append(store.occurrences, chosen)
	store.tokens = map[int64][]analyzer.Token{1: first.Tokens}
	store.entities = map[int64][]analyzer.NamedEntity{1: {{FirstWord: 5, LastWord: 5, Type: analyzer.NamedEntityPerson}}}
	addSentence(store, 2, "auf")
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})

	require.NoError(t, work(worker))
	require.NotNil(t, store.ready)
	assert.Equal(t, first.Text, store.ready.Sentence, "the safe first anchor is chosen despite the later name")
}

func TestWorkFindsNoSentenceWhenEveryTargetIsInsideANamedEntity(t *testing.T) {
	store := &fakeStore{}
	addSentence(store, 1, "mit")
	addSentence(store, 2, "auf")
	store.entities = map[int64][]analyzer.NamedEntity{
		1: {{FirstWord: 5, LastWord: 5, Type: analyzer.NamedEntityPlace}},
		2: {{FirstWord: 5, LastWord: 5, Type: analyzer.NamedEntityPlace}},
	}
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})

	require.NoError(t, work(worker))
	assert.Nil(t, store.ready)
	assert.Equal(t, domain.StudyOmissionSentenceQuality, store.unpreparable)
}

func TestWorkIsUnchangedWhenTheRunHasNoEntities(t *testing.T) {
	store := &fakeStore{}
	inside := addSentence(store, 1, "mit")
	addSentence(store, 2, "auf")
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})

	require.NoError(t, work(worker))
	require.NotNil(t, store.ready)
	assert.Equal(t, inside, store.ready.Sentence, "a run without entities keeps its first sentence")
}

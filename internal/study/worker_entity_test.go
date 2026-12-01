package study

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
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

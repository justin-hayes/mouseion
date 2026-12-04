package study

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func refreshWorker(store *fakeStore) *MaterialWorker {
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})
	store.material = domain.StudyMaterial{
		ID: "m2", Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", State: domain.StudyMaterialPending,
		RefreshOfID: "m1", BookID: otherBook, AnalysisRunID: "run-" + otherBook, CorpusID: "corpus-" + otherBook,
		SentenceOrdinal: 1, TokenOrdinal: 0,
	}
	return worker
}

func TestWorkPreparesARefreshFromItsPinnedOccurrence(t *testing.T) {
	pinned := occurrence(otherBook, goodText, 1)
	store := &fakeStore{
		pinned:      pinned,
		occurrences: []domain.ConcordanceResultOccurrence{pinned},
	}
	enricher := &fakeEnricher{meaning: resolved()}
	worker := refreshWorker(store)
	worker.Enricher = enricher

	require.NoError(t, work(worker))
	require.NotNil(t, store.ready, "omission %q evidence %q", store.unpreparable, store.evidence)
	assert.Equal(t, goodText, store.ready.Sentence, "the pinned occurrence's new sentence is used")
	assert.Equal(t, "Haus", store.ready.TargetWord)
	assert.Equal(t, pinned.BookID, store.ready.BookID)
	assert.Equal(t, pinned.AnalysisRunID, store.ready.AnalysisRunID)
	assert.Equal(t, pinned.SentenceOrdinal, store.ready.SentenceOrdinal)
	assert.Empty(t, store.priorities, "no Representative sentence is searched")
	require.Len(t, enricher.requests, 1)
	assert.Equal(t, goodText, enricher.requests[0].ExampleSentence)
}

// A refresh keeps pinning the same occurrence even when the learner has since
// moved past it into the Book's unread part (spec #3261): the no-spoiler rule is
// for new material only.
func TestWorkPreparesARefreshFromAnOccurrenceNowInTheUnreadPart(t *testing.T) {
	pinned := occurrence(otherBook, goodText, 1)
	store := &fakeStore{
		pinned:      pinned,
		occurrences: []domain.ConcordanceResultOccurrence{pinned},
		unread:      []domain.StudyUnreadPart{{BookID: otherBook, StartBookOffset: 0}},
	}
	enricher := &fakeEnricher{meaning: resolved()}
	worker := refreshWorker(store)
	worker.Enricher = enricher

	require.NoError(t, work(worker))
	require.NotNil(t, store.ready)
	assert.Equal(t, goodText, store.ready.Sentence, "the pinned occurrence is still used")
	assert.Equal(t, pinned.BookID, store.ready.BookID)
}

func TestWorkRecordsAFailedRefreshWithItsPinnedEvidence(t *testing.T) {
	pinned := occurrence(otherBook, "Haus.", 1)
	store := &fakeStore{
		pinned:      pinned,
		occurrences: []domain.ConcordanceResultOccurrence{pinned},
	}
	enricher := &fakeEnricher{meaning: resolved()}
	worker := refreshWorker(store)
	worker.Enricher = enricher

	require.NoError(t, work(worker))
	assert.Equal(t, domain.StudyOmissionSentenceQuality, store.unpreparable)
	assert.Equal(t, domain.StudyEvidenceFingerprint([]domain.StudyOccurrenceRef{pinned.StudyRef()}), store.evidence,
		"the failed refresh remembers only the occurrence it was pinned to")
	assert.Nil(t, store.ready)
	assert.Empty(t, enricher.requests)
}

func TestWorkDiscardsARefreshWhoseOccurrenceNoLongerIdentifiesTheWord(t *testing.T) {
	cases := map[string]func(*domain.ConcordanceResultOccurrence){
		"the occurrence is excluded":          func(o *domain.ConcordanceResultOccurrence) { o.Excluded = true },
		"the effective lemma is another word": func(o *domain.ConcordanceResultOccurrence) { o.EffectiveLemma = "hof" },
		"the part of speech differs":          func(o *domain.ConcordanceResultOccurrence) { o.UPOS = "VERB" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			pinned := occurrence(otherBook, goodText, 1)
			mutate(&pinned)
			store := &fakeStore{pinned: pinned}
			enricher := &fakeEnricher{meaning: resolved()}
			require.NoError(t, work(refreshWorker(store)))
			assert.Equal(t, domain.StudyOmissionSentenceQuality, store.unpreparable, "the refresh is discarded")
			assert.Nil(t, store.ready)
			assert.Empty(t, enricher.requests, "no provider is asked")
		})
	}
}

func TestRefreshAllowedSkipsARetiredSentence(t *testing.T) {
	current := domain.StudyOccurrenceRef{BookID: "b", AnalysisRunID: "run-2", CorpusID: "c2", SentenceOrdinal: 4, TokenOrdinal: 1}
	retired := []domain.StudyOccurrenceRef{{BookID: "b", AnalysisRunID: "run-1", CorpusID: "c1", SentenceOrdinal: 2, TokenOrdinal: 1}}

	assert.True(t, refreshAllowed(retired, current), "a sentence retired in another run is resolved by the store, not this ref")
	retired = append(retired, domain.StudyOccurrenceRef{BookID: "b", AnalysisRunID: "run-2", CorpusID: "c2", SentenceOrdinal: 4, TokenOrdinal: 9})
	assert.False(t, refreshAllowed(retired, current), "any token of the retired sentence is retired")
	assert.True(t, refreshAllowed(nil, current))
}

func TestRefreshRetryNeededOnlyForNewEvidenceOrDictionary(t *testing.T) {
	current := domain.StudyOccurrenceRef{BookID: "b", AnalysisRunID: "run-2", CorpusID: "c2", SentenceOrdinal: 4, TokenOrdinal: 1}
	fingerprint := domain.StudyEvidenceFingerprint([]domain.StudyOccurrenceRef{current})
	failed := domain.StudyRefresh{State: domain.StudyMaterialUnpreparable, EvidenceFingerprint: fingerprint}

	assert.False(t, refreshRetryNeeded(failed, current, ""), "the same evidence is not tried again")
	assert.False(t, refreshRetryNeeded(domain.StudyRefresh{State: domain.StudyMaterialPending}, current, ""), "a pending refresh still has its job")
	newer := current
	newer.AnalysisRunID = "run-3"
	assert.True(t, refreshRetryNeeded(failed, newer, ""), "a new analysis run is new evidence")

	noEntry := domain.StudyRefresh{State: domain.StudyMaterialUnpreparable, EvidenceFingerprint: fingerprint,
		OmissionReason: domain.StudyOmissionNoDictionaryEntry, OmissionDictionaryPin: "pin-1"}
	assert.False(t, refreshRetryNeeded(noEntry, current, "pin-1"), "the same dictionary is not asked again")
	assert.True(t, refreshRetryNeeded(noEntry, current, "pin-2"), "a different dictionary may answer")
}

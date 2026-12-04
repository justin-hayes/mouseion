package study

import (
	"errors"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newReviewContextSourceEvidenceFixture is a mature Greek word whose Learned
// meaning cites sense n100.1 of entry n100, with two other occurrences.
func newReviewContextSourceEvidenceFixture(t *testing.T) (*ReviewContextWorker, *reviewContextFakeStore, *fluencyFakeEnricher) {
	t.Helper()
	worker, store, enricher := newReviewContextFixture()
	store.progress.Language, store.progress.CanonicalLemma = "grc", "haus"
	store.material.Language, store.material.CanonicalLemma = "grc", "haus"
	store.progress.LearnedCitations = domain.StudyCitations{SenseIDs: []string{"n100.1"}, EntryIDs: []string{"n100"}, DictionaryPin: "lsj-pin-1"}
	store.addOccurrence(2, "hausa", map[string]string{"Number": "Plur"})
	store.addOccurrence(3, "hausb", map[string]string{"Case": "Gen"})
	lexicon := &greekLexicon{entry: syntheticLSJ(), found: true}
	worker.Evidence = &SourceEvidence{Lexical: lexicon, Translations: &fakeTranslations{}, MaySend: func(string) error { return nil }}
	worker.MaySendAgreement = func(string) error { return nil }
	return worker, store, enricher
}

// newReviewContextLatinFixture is a mature Latin word whose Learned meaning
// cites sense s1 of entry n9, with stacked homographs n9 and n10 that both hold
// a sense s1 (Lewis & Short sense IDs are only unique within an entry).
func newReviewContextLatinFixture(t *testing.T) (*ReviewContextWorker, *reviewContextFakeStore, *fluencyFakeEnricher) {
	t.Helper()
	worker, store, enricher := newReviewContextSourceEvidenceFixture(t)
	store.progress.Language, store.progress.CanonicalLemma = "la", "dico"
	store.material.Language, store.material.CanonicalLemma = "la", "dico"
	store.progress.LearnedCitations = domain.StudyCitations{SenseIDs: []string{"s1"}, EntryIDs: []string{"n9"}, DictionaryPin: "ls-pin-1"}
	entries := stackedDico()
	entries[0].Senses[0].ID, entries[1].Senses[0].ID = "s1", "s1"
	worker.Evidence.Lexical = &latinLexicon{entries: entries}
	return worker, store, enricher
}

func TestReviewContextSourceEvidencePassStoresTheCitedSenses(t *testing.T) {
	worker, store, enricher := newReviewContextSourceEvidenceFixture(t)
	enricher.passFor = map[string]enrichment.EvidenceAssistedMeaning{
		"hausa": {Gloss: "an account", SentenceTranslation: "An account.", SentenceTranslationTargets: []string{"account"}, CitedSenseIDs: []string{enrichment.EntryEvidenceID("n100", "n100.2")}},
	}

	require.NoError(t, reviewContextWork(worker))

	require.Len(t, store.recorded, 1)
	record := store.recorded[0]
	assert.Equal(t, domain.FluencyAgrees, record.Agreement)
	assert.Equal(t, "an account", record.Gloss, "the context keeps the pass's own Gloss, which its cited senses belong to")
	assert.Equal(t, domain.StudyCitations{SenseIDs: []string{"n100.2"}, EntryIDs: []string{"n100"}, DictionaryPin: "lsj-pin-1"}, record.Cited)
	require.Len(t, enricher.variant, 1)
	assert.Equal(t, []string{"word"}, enricher.variant[0].learned, "the Learned meaning's cited senses carry their definitions")
	assert.Equal(t, []string{"account"}, enricher.variant[0].occurred)
}

func TestReviewContextSourceEvidenceSeedsItsFluencyContextWithCitedSenses(t *testing.T) {
	worker, store, enricher := newReviewContextSourceEvidenceFixture(t)
	seed := fluencyContextForSeed(99)
	seed.Cited = domain.StudyCitations{SenseIDs: []string{"n100.1"}, EntryIDs: []string{"n100"}, DictionaryPin: "lsj-pin-1"}
	store.existing = []domain.FluencyContext{seed}

	require.NoError(t, reviewContextWork(worker))

	assert.Empty(t, enricher.passes, "seeding makes no evidence-assisted pass")
	assert.Empty(t, enricher.variant, "seeding makes no agreement call")
	assert.Empty(t, enricher.requests, "seeding sends nothing to a provider")
	require.Len(t, store.recorded, 1)
	record := store.recorded[0]
	assert.Equal(t, seed.ID, record.SeededFromFluencyContextID)
	assert.Equal(t, seed.Cited, record.Cited, "the seed keeps its cited senses")
	assert.Equal(t, domain.FluencyAgrees, record.Agreement)
	assert.Empty(t, store.exhausted, "a seed means the word is not exhausted")
}

func TestReviewContextSourceEvidenceAnUncitedCandidateIsKeptDisagreeing(t *testing.T) {
	cases := map[string]enrichment.EvidenceAssistedMeaning{
		"context only":     {Gloss: "an account", SentenceTranslation: "An account.", ContextOnly: true},
		"abstention":       {SentenceTranslation: "An account.", ContextOnly: true, UnresolvedReason: "no sense fits"},
		"invalid citation": {InvalidCitation: true},
		"unknown sense":    {Gloss: "an account", SentenceTranslation: "An account.", CitedSenseIDs: []string{enrichment.EntryEvidenceID("n100", "nope")}},
	}
	for name, answer := range cases {
		t.Run(name, func(t *testing.T) {
			worker, store, enricher := newReviewContextSourceEvidenceFixture(t)
			enricher.passFor = map[string]enrichment.EvidenceAssistedMeaning{"hausa": answer, "hausb": answer}

			require.NoError(t, reviewContextWork(worker))

			assert.Empty(t, enricher.variant, "nothing to compare, so no agreement call")
			require.Len(t, store.recorded, 2)
			for _, record := range store.recorded {
				assert.Equal(t, domain.FluencyReasonUndefendable, record.Reason)
				assert.Equal(t, domain.FluencyDisagrees, record.Agreement)
				assert.True(t, record.Cited.Empty())
				assert.Equal(t, answer.Gloss, record.Gloss)
			}
			_, ready := reviewContextState(store.contexts, store.progress.ID)
			assert.False(t, ready, "a disagreeing context is never shown")
		})
	}
}

func TestReviewContextLatinContextCitingAnotherHomographIsADifferentMeaning(t *testing.T) {
	worker, store, enricher := newReviewContextLatinFixture(t)
	other := enrichment.EvidenceAssistedMeaning{Gloss: "to say", SentenceTranslation: "He says.", CitedSenseIDs: []string{enrichment.EntryEvidenceID("n10", "s1")}}
	enricher.passFor = map[string]enrichment.EvidenceAssistedMeaning{"hausa": other, "hausb": other}

	require.NoError(t, reviewContextWork(worker))

	assert.Empty(t, enricher.variant, "a different entry on the same pin makes no agreement call, though the sense ID is shared")
	require.Len(t, store.recorded, 2)
	for _, record := range store.recorded {
		assert.Equal(t, domain.FluencyReasonDifferentMeaning, record.Reason)
		assert.Equal(t, domain.FluencyDisagrees, record.Agreement)
		assert.Equal(t, []string{"n10"}, record.Cited.EntryIDs)
	}
	_, ready := reviewContextState(store.contexts, store.progress.ID)
	assert.False(t, ready, "a different meaning is evidence, not a card")
}

func TestReviewContextSourceEvidenceSendsNothingWhileEitherAssessmentIsNotRecorded(t *testing.T) {
	gates := map[string]func(*ReviewContextWorker){
		"variant": func(w *ReviewContextWorker) {
			w.MaySendAgreement = func(string) error { return enrichment.ErrProviderAssessmentNotRecorded }
		},
		"pass": func(w *ReviewContextWorker) {
			w.Evidence.MaySend = func(string) error { return enrichment.ErrProviderAssessmentNotRecorded }
		},
		"no evidence": func(w *ReviewContextWorker) { w.Evidence = nil },
		"no gate":     func(w *ReviewContextWorker) { w.MaySendAgreement = nil },
	}
	for name, gate := range gates {
		t.Run(name, func(t *testing.T) {
			worker, store, enricher := newReviewContextSourceEvidenceFixture(t)
			gate(worker)

			require.NoError(t, reviewContextWork(worker), "the job ends; opening Today enqueues it again later")
			assert.Empty(t, enricher.passes)
			assert.Empty(t, enricher.variant)
			assert.Empty(t, enricher.requests)
			assert.Empty(t, store.recorded)
		})
	}
}

func TestReviewContextSourceEvidenceWaitsForAMissingDictionary(t *testing.T) {
	worker, store, enricher := newReviewContextSourceEvidenceFixture(t)
	worker.Evidence.Lexical = nil
	assert.True(t, isSnooze(reviewContextWork(worker)), "a missing dictionary waits; it is never an answer")
	worker.Evidence.Lexical = &greekLexicon{}
	assert.True(t, isSnooze(reviewContextWork(worker)), "a dictionary with no entry yet waits too")
	assert.Empty(t, enricher.passes)
	assert.Empty(t, store.recorded)
}

func TestReviewContextSourceEvidenceRecordsExhaustionWhileItsGateIsClosed(t *testing.T) {
	worker, store, _ := newReviewContextSourceEvidenceFixture(t)
	for _, item := range store.occurrences[1:] {
		store.contexts = append(store.contexts, domain.ReviewContext{
			ProgressID: "p1", Agreement: domain.FluencyDisagrees, Reason: domain.FluencyReasonUndefendable,
			AnalysisRunID: item.AnalysisRunID, SentenceOrdinal: item.SentenceOrdinal, TokenOrdinal: item.TokenOrdinal,
		})
	}
	worker.MaySendAgreement = func(string) error { return enrichment.ErrProviderAssessmentNotRecorded }

	require.NoError(t, reviewContextWork(worker))
	assert.Len(t, store.exhausted, 1, "nothing is left to ask, whatever the gate says")
}

func TestReviewContextSourceEvidenceProviderFailureIsRetriedNotRecorded(t *testing.T) {
	worker, store, enricher := newReviewContextSourceEvidenceFixture(t)
	enricher.err = errors.New("provider unavailable")
	err := reviewContextWork(worker)
	require.Error(t, err)
	assert.False(t, isSnooze(err))
	assert.Empty(t, store.recorded)

	enricher.err = enrichment.ErrExternalNotConfigured
	assert.True(t, isSnooze(reviewContextWork(worker)))
}

package study

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type reviewContextFakeStore struct {
	*fluencyFakeStore
	contexts []domain.ReviewContext
	recorded []domain.ReviewContextRecord
}

func (s *reviewContextFakeStore) ListStudyReviewContexts(_ context.Context, _, _, progressID string) ([]domain.ReviewContext, error) {
	var contexts []domain.ReviewContext
	for _, item := range s.contexts {
		if progressID == "" || item.ProgressID == progressID {
			contexts = append(contexts, item)
		}
	}
	return contexts, nil
}

// ListStudyFluencyContexts returns what the store's visible read would: a
// retired occurrence, a sentence an Analysis update changed and an agreement
// older than the Learned meaning are left out.
func (s *reviewContextFakeStore) ListStudyFluencyContexts(_ context.Context, _, _ string) ([]domain.FluencyContext, error) {
	visible := make([]domain.FluencyContext, 0, len(s.existing))
	for _, item := range s.existing {
		if s.fluencyVisible(item) {
			visible = append(visible, item)
		}
	}
	return visible, nil
}

func (s *reviewContextFakeStore) fluencyVisible(item domain.FluencyContext) bool {
	ref := domain.StudyOccurrenceRef{
		BookID: item.BookID, AnalysisRunID: item.AnalysisRunID, CorpusID: item.CorpusID,
		SentenceOrdinal: item.SentenceOrdinal, TokenOrdinal: item.TokenOrdinal,
	}
	if domain.RetiredStudyOccurrence(s.retired, ref) {
		return false
	}
	if item.Agreement == domain.FluencyAgrees && !s.progress.MeaningRefreshedAt.IsZero() && item.CreatedAt.Before(s.progress.MeaningRefreshedAt) {
		return false
	}
	for _, occurrence := range s.occurrences {
		if occurrence.AnalysisRunID == item.AnalysisRunID && occurrence.SentenceOrdinal == item.SentenceOrdinal && occurrence.SentenceText != "" {
			return strings.TrimSpace(occurrence.SentenceText) == strings.TrimSpace(item.Sentence)
		}
	}
	return true
}

func (s *reviewContextFakeStore) RecordStudyReviewContext(_ context.Context, _ string, record domain.ReviewContextRecord) error {
	for _, item := range s.contexts {
		if item.ProgressID == record.ProgressID && item.AnalysisRunID == record.AnalysisRunID &&
			item.SentenceOrdinal == record.SentenceOrdinal && item.TokenOrdinal == record.TokenOrdinal {
			return domain.ErrReviewContextNotStored
		}
		if record.SeededFromFluencyContextID != "" && item.SeededFromFluencyContextID == record.SeededFromFluencyContextID {
			return domain.ErrReviewContextNotStored
		}
	}
	s.recorded = append(s.recorded, record)
	s.contexts = append(s.contexts, domain.ReviewContext{
		ID: fmt.Sprintf("context-%d", len(s.contexts)+1), ProgressID: record.ProgressID,
		Agreement: record.Agreement, Reason: record.Reason,
		BookID: record.BookID, AnalysisRunID: record.AnalysisRunID, CorpusID: record.CorpusID,
		SentenceOrdinal: record.SentenceOrdinal, TokenOrdinal: record.TokenOrdinal,
		Sentence: record.Sentence, TargetWord: record.TargetWord, Gloss: record.Gloss,
		SentenceTranslation: record.SentenceTranslation, SentenceTranslationTargets: record.SentenceTranslationTargets,
		Form: record.Form, RankingStep: record.RankingStep,
		SeededFromFluencyContextID: record.SeededFromFluencyContextID,
	})
	return nil
}

func newReviewContextFixture() (*ReviewContextWorker, *reviewContextFakeStore, *fluencyFakeEnricher) {
	inner := &fluencyFakeStore{
		tokens: map[int64][]analyzer.Token{},
		progress: domain.StudyProgress{
			ID: "p1", StudyItem: domain.StudyItem{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}, MaterialID: "m1", LearnedMeaning: "a building",
			Memory: domain.StudyMemory{State: domain.StudyStateReview, ScheduledDays: 30},
		},
	}
	store := &reviewContextFakeStore{fluencyFakeStore: inner}
	introduced := store.addOccurrence(1, "haus", nominative())
	store.material = domain.StudyMaterial{
		ID: "m1", Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", State: domain.StudyMaterialReady,
		Sentence: introduced, TargetWord: "haus", CorpusID: "corpus-" + otherBook, SentenceOrdinal: 1, TokenOrdinal: store.occurrences[0].TokenOrdinal,
	}
	enricher := &fluencyFakeEnricher{disagree: map[string]bool{}}
	return &ReviewContextWorker{Store: store, Enricher: enricher, MaySend: func(string) error { return nil }}, store, enricher
}

func reviewContextWork(w *ReviewContextWorker) error {
	return w.Work(context.Background(), &river.Job[PrepareReviewContextArgs]{Args: PrepareReviewContextArgs{OwnerID: "owner", ProgressID: "p1"}})
}

// fluencyContextForSeed is a still-valid agreeing Fluency context of the
// fixture's word in the given form.
func fluencyContextForSeed(ordinal int64, surface, features string) domain.FluencyContext {
	return domain.FluencyContext{
		ID: "fluency-1", OwnerID: "owner", ProgressID: "p1",
		Agreement: domain.FluencyAgrees, Reason: domain.FluencyReasonSameMeaning,
		BookID: otherBook, AnalysisRunID: "run-" + otherBook, CorpusID: "corpus-" + otherBook,
		SentenceOrdinal: ordinal, TokenOrdinal: 0,
		Sentence: "Ein " + surface + " steht am See.", TargetWord: surface,
		Gloss: "a building", SentenceTranslation: "A house stands by the lake.",
		SentenceTranslationTargets: []string{"house"},
		Form:                       domain.FluencyForm{Surface: surface, Features: features},
		CreatedAt:                  time.Now(),
	}
}

func TestReviewContextWorkerSeedsAnAgreeingFluencyContext(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	seed := fluencyContextForSeed(2, "haeuser", "Case=Nom|Number=Plur")
	store.existing = []domain.FluencyContext{seed}

	require.NoError(t, reviewContextWork(worker))
	assert.Empty(t, enricher.requests, "seeding makes no provider call")
	require.Len(t, store.recorded, 1)
	assert.Equal(t, seed.ID, store.recorded[0].SeededFromFluencyContextID, "the row records that it was seeded")
	assert.Equal(t, domain.FluencyAgrees, store.recorded[0].Agreement)
	assert.Equal(t, 3, store.recorded[0].RankingStep)
	assert.Equal(t, seed.Sentence, store.recorded[0].Sentence)
	assert.Equal(t, seed.Form, store.recorded[0].Form)
}

func TestReviewContextWorkerSeedsAFluencyContextAtMostOnce(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	store.existing = []domain.FluencyContext{fluencyContextForSeed(2, "haeuser", "Case=Nom|Number=Plur")}

	require.NoError(t, reviewContextWork(worker))
	require.Len(t, store.recorded, 1)
	// With the seeded context used, the word needs another; the occurrence index
	// keeps the same Fluency context from being copied again.
	store.contexts[0].Used = true

	require.NoError(t, reviewContextWork(worker))
	assert.Len(t, store.recorded, 1)
	assert.Empty(t, enricher.requests)
}

func TestReviewContextWorkerSeedsWhenTheProviderGateIsClosed(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	worker.MaySend = func(string) error { return enrichment.ErrProviderAssessmentNotRecorded }
	seed := fluencyContextForSeed(2, "haeuser", "Case=Nom|Number=Plur")
	store.existing = []domain.FluencyContext{seed}

	require.NoError(t, reviewContextWork(worker))
	assert.Empty(t, enricher.requests, "a seed needs no provider call")
	require.Len(t, store.recorded, 1)
	assert.Equal(t, seed.ID, store.recorded[0].SeededFromFluencyContextID)
}

func TestReviewContextWorkerDoesNotSeedBehindAnUnseededCandidateWhenTheGateIsClosed(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	worker.MaySend = func(string) error { return enrichment.ErrProviderAssessmentNotRecorded }
	// The seed is step 4, behind an unassessed different form (step 3).
	store.existing = []domain.FluencyContext{fluencyContextForSeed(3, "haus", "Case=Nom|Number=Sing")}
	store.addOccurrence(2, "haeuser", map[string]string{"Case": "Nom", "Number": "Plur"})

	require.NoError(t, reviewContextWork(worker))
	assert.Empty(t, enricher.requests, "nothing may be sent")
	assert.Empty(t, store.recorded, "the seed ranked behind the unassessed candidate is not copied")
}

func TestReviewContextWorkerDoesNotSeedAnInvalidFluencyContext(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*reviewContextFakeStore, *domain.FluencyContext)
	}{
		{"disagreeing", func(_ *reviewContextFakeStore, seed *domain.FluencyContext) {
			seed.Agreement, seed.Reason = domain.FluencyDisagrees, domain.FluencyReasonDifferentMeaning
		}},
		{"retired", func(store *reviewContextFakeStore, seed *domain.FluencyContext) {
			store.retired = []domain.StudyOccurrenceRef{{
				BookID: seed.BookID, AnalysisRunID: seed.AnalysisRunID, CorpusID: seed.CorpusID,
				SentenceOrdinal: seed.SentenceOrdinal, TokenOrdinal: seed.TokenOrdinal,
			}}
		}},
		{"sentence changed", func(_ *reviewContextFakeStore, seed *domain.FluencyContext) {
			// The introducing occurrence holds a different sentence now.
			seed.SentenceOrdinal = 1
			seed.Sentence = "An earlier sentence."
		}},
		{"meaning refreshed", func(store *reviewContextFakeStore, seed *domain.FluencyContext) {
			seed.CreatedAt = time.Now().Add(-time.Hour)
			store.progress.MeaningRefreshedAt = time.Now()
		}},
		{"corrected re-introduction", func(store *reviewContextFakeStore, seed *domain.FluencyContext) {
			// The visible read does not know about a corrected re-introduction;
			// the worker judges it against the later event time.
			seed.CreatedAt = time.Now().Add(-time.Hour)
			store.progress.CorrectedAt = time.Now()
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			worker, store, enricher := newReviewContextFixture()
			seed := fluencyContextForSeed(2, "haeuser", "Case=Nom|Number=Plur")
			test.mutate(store, &seed)
			store.existing = []domain.FluencyContext{seed}

			require.NoError(t, reviewContextWork(worker))
			assert.Empty(t, store.recorded)
			assert.Empty(t, enricher.requests)
		})
	}
}

func TestReviewContextWorkerPrefersAHigherStepUnseededCandidate(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	// The seed is only another sentence in the introduced form (step 4).
	store.existing = []domain.FluencyContext{fluencyContextForSeed(3, "haus", "Case=Nom|Number=Sing")}
	store.addOccurrence(2, "haeuser", map[string]string{"Case": "Nom", "Number": "Plur"})

	require.NoError(t, reviewContextWork(worker))
	require.Len(t, enricher.requests, 1)
	assert.Equal(t, "haeuser", enricher.requests[0].TargetWord, "the higher-step unseeded candidate is assessed first")
	require.Len(t, store.recorded, 1)
	assert.Empty(t, store.recorded[0].SeededFromFluencyContextID, "the seed ranked behind it is not copied")
}

func TestReviewContextWorkerSeedsAHigherStepCandidateWithoutACall(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	seed := fluencyContextForSeed(3, "haeuser", "Case=Nom|Number=Plur")
	store.existing = []domain.FluencyContext{seed}
	// Only another sentence in the introduced form (step 4) is unassessed.
	sentence := store.addOccurrence(2, "haus", nominative())
	store.occurrences[1].SentenceText = strings.Replace(sentence, "Anna", "Emma", 1)

	require.NoError(t, reviewContextWork(worker))
	assert.Empty(t, enricher.requests, "the higher-step seed is copied without a call")
	require.Len(t, store.recorded, 1)
	assert.Equal(t, seed.ID, store.recorded[0].SeededFromFluencyContextID)
	assert.Equal(t, 3, store.recorded[0].RankingStep)
}

func TestReviewContextWorkerPreparesOneAheadInRankOrder(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	// Listed in concordance order: same form first, then a different form.
	store.addOccurrence(2, "hausa", nominative())
	store.addOccurrence(3, "haeuser", map[string]string{"Number": "Plur", "Case": "Nom"})
	store.addOccurrence(4, "hauses", map[string]string{"Number": "Sing", "Case": "Gen"})

	require.NoError(t, reviewContextWork(worker))
	require.Len(t, enricher.requests, 1, "asking stops at the first agreement")
	assert.Equal(t, "haeuser", enricher.requests[0].TargetWord, "a different form is asked about before the introduced form")
	assert.NotEqual(t, store.material.Sentence, enricher.requests[0].ExampleSentence, "the introducing sentence is never a Review context")
	assert.Equal(t, "a building", enricher.meanings[0], "the request carries the learned meaning")
	require.Len(t, store.recorded, 1)
	assert.Equal(t, domain.FluencyAgrees, store.recorded[0].Agreement)
	assert.Equal(t, 3, store.recorded[0].RankingStep, "a different form is step 3")
	assert.NotEmpty(t, store.recorded[0].Form.Features)

	// One ahead is enough: a ready unused context stops another scan, and the
	// provider is not asked again.
	require.NoError(t, reviewContextWork(worker))
	assert.Len(t, enricher.requests, 1)
}

func TestReviewContextWorkerKeepsDisagreeingCandidatesUnshown(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	store.addOccurrence(2, "haeuser", map[string]string{"Number": "Plur"})
	store.addOccurrence(3, "hauses", map[string]string{"Case": "Gen"})
	enricher.disagree["haeuser"] = true

	require.NoError(t, reviewContextWork(worker))
	require.Len(t, store.recorded, 2, "a disagreeing answer is kept, and asking continues")
	assert.Equal(t, domain.FluencyDisagrees, store.recorded[0].Agreement, "the occurrence is kept as evidence")
	assert.Equal(t, domain.FluencyReasonIdiomatic, store.recorded[0].Reason)
	assert.Equal(t, "to be fine", store.recorded[0].Gloss)
	assert.Equal(t, domain.FluencyAgrees, store.recorded[1].Agreement)
}

func TestReviewContextWorkerSendsNothingWithoutTheAssessment(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	store.addOccurrence(2, "haeuser", map[string]string{"Number": "Plur"})
	worker.MaySend = func(string) error { return enrichment.ErrProviderAssessmentNotRecorded }

	require.NoError(t, reviewContextWork(worker), "the job ends; the page enqueues it again later")
	assert.Empty(t, enricher.requests)
	assert.Empty(t, store.recorded)
}

func TestReviewContextWorkerRotatesOnlyMatureWords(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*domain.StudyProgress)
	}{
		{"learning", func(p *domain.StudyProgress) { p.Memory.State = domain.StudyStateLearning }},
		{"relearning", func(p *domain.StudyProgress) { p.Memory.State = domain.StudyStateRelearning }},
		{"below maturity", func(p *domain.StudyProgress) { p.Memory.ScheduledDays = 20 }},
		{"held", func(p *domain.StudyProgress) { p.Held = true }},
		{"idiom", func(p *domain.StudyProgress) { p.ItemKind = domain.StudyItemIdiom }},
	} {
		t.Run(test.name, func(t *testing.T) {
			worker, store, enricher := newReviewContextFixture()
			store.addOccurrence(2, "haeuser", map[string]string{"Number": "Plur"})
			test.mutate(&store.progress)
			require.NoError(t, reviewContextWork(worker))
			assert.Empty(t, enricher.requests, "a non-rotating review keeps its introducing sentence")
			assert.Empty(t, store.recorded)
		})
	}
}

func TestReviewContextWorkerRecordsAnotherSentenceInTheSameForm(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	// Same form as the introduction: only another sentence of it is available.
	// Change the subject so the sentence text differs while the target's form
	// stays the introduced one.
	sentence := store.addOccurrence(2, "haus", nominative())
	store.occurrences[1].SentenceText = strings.Replace(sentence, "Anna", "Emma", 1)

	require.NoError(t, reviewContextWork(worker))
	require.Len(t, store.recorded, 1)
	assert.Equal(t, 4, store.recorded[0].RankingStep, "the same form is step 4")
	assert.NotEqual(t, store.material.Sentence, enricher.requests[0].ExampleSentence)
}

package study

import (
	"context"
	"errors"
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
	// metForms are the forms the learner met in reading, by identity.
	metForms map[domain.LookupIdentity]domain.ReviewContextFormTimes
	// shownForms are the forms Study has shown, by word.
	shownForms domain.StudyEvidenceForms
	// exhausted holds when each Review-context scan that found nothing left to
	// ask began.
	exhausted []time.Time
}

func (s *reviewContextFakeStore) IdentityEncounterForms(_ context.Context, _ string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.ReviewContextFormTimes, error) {
	met := map[domain.LookupIdentity]domain.ReviewContextFormTimes{}
	for _, identity := range identities {
		if forms, ok := s.metForms[identity]; ok {
			met[identity] = forms
		}
	}
	return met, nil
}

func (s *reviewContextFakeStore) StudyEvidenceForms(context.Context, string, string) (domain.StudyEvidenceForms, error) {
	if s.shownForms == nil {
		return domain.StudyEvidenceForms{}, nil
	}
	return s.shownForms, nil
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

func (s *reviewContextFakeStore) RecordStudyReviewContext(_ context.Context, _ string, record domain.ReviewContextRecord) error {
	for _, item := range s.contexts {
		if item.ProgressID == record.ProgressID && item.AnalysisRunID == record.AnalysisRunID &&
			item.SentenceOrdinal == record.SentenceOrdinal && item.TokenOrdinal == record.TokenOrdinal {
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
	})
	return nil
}

func (s *reviewContextFakeStore) RecordStudyReviewContextExhausted(_ context.Context, _, _ string, scannedAt time.Time) error {
	s.exhausted = append(s.exhausted, scannedAt)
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

func TestReviewContextWorkerPreparesWhenTheOnlyContextIsStale(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	store.addOccurrence(2, "haeuser", map[string]string{"Number": "Plur"})
	store.contexts = append(store.contexts, domain.ReviewContext{
		ID: "context-stale", ProgressID: "p1", Agreement: domain.FluencyAgrees, Reason: domain.FluencyReasonSameMeaning,
		AnalysisRunID: "run-stale", CorpusID: "corpus-stale", SentenceOrdinal: 9,
		Sentence: "Ein altes Haus.", Stale: true,
	})

	require.NoError(t, reviewContextWork(worker))
	require.Len(t, enricher.requests, 1, "a stale context is not ready, so preparation runs")
	require.Len(t, store.recorded, 1, "a replacement is stored")
	assert.Equal(t, domain.FluencyAgrees, store.recorded[0].Agreement)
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

func TestReviewContextWorkerRecordsAWordWhoseCandidatesAreAllAssessedAsExhausted(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	store.addOccurrence(2, "haeuser", map[string]string{"Number": "Plur"})
	item := store.occurrences[1]
	store.contexts = []domain.ReviewContext{{ProgressID: "p1", Agreement: domain.FluencyDisagrees, Reason: domain.FluencyReasonUndefendable, AnalysisRunID: item.AnalysisRunID, SentenceOrdinal: item.SentenceOrdinal, TokenOrdinal: item.TokenOrdinal}}
	before := time.Now()

	require.NoError(t, reviewContextWork(worker))
	assert.Empty(t, enricher.requests)
	require.Len(t, store.exhausted, 1)
	assert.False(t, store.exhausted[0].Before(before), "the scan is dated by its start")
}

func TestReviewContextWorkerRecordsAWordWithNoOtherOccurrenceAsExhausted(t *testing.T) {
	worker, store, _ := newReviewContextFixture()

	require.NoError(t, reviewContextWork(worker))
	assert.Len(t, store.exhausted, 1)
}

func TestReviewContextWorkerRecordsExhaustionWithoutARecordedAssessment(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	worker.MaySend = func(string) error { return enrichment.ErrProviderAssessmentNotRecorded }

	require.NoError(t, reviewContextWork(worker))
	assert.Empty(t, enricher.requests)
	assert.Len(t, store.exhausted, 1, "that nothing is left to ask does not depend on the provider")
}

func TestReviewContextWorkerDoesNotRecordExhaustionWhileCandidatesRemain(t *testing.T) {
	worker, store, _ := newReviewContextFixture()
	store.addOccurrence(2, "haeuser", map[string]string{"Number": "Plur"})
	worker.MaySend = func(string) error { return enrichment.ErrProviderAssessmentNotRecorded }

	require.NoError(t, reviewContextWork(worker))
	assert.Empty(t, store.exhausted, "an unassessed candidate is left")
}

func TestReviewContextWorkerDoesNotRecordExhaustionWhenItStopsAtTheAskLimit(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	store.onePage = true
	for i := range maxReviewContextAsks + 1 {
		surface := "haus" + string(rune('a'+i))
		store.addOccurrence(int64(i+2), surface, map[string]string{"Case": surface})
		enricher.disagree[surface] = true
	}

	require.NoError(t, reviewContextWork(worker))
	require.Len(t, enricher.requests, maxReviewContextAsks)
	assert.Empty(t, store.exhausted, "a candidate is left beyond the ask limit")
}

func TestReviewContextWorkerDoesNotRecordExhaustionWhenAProviderFailureStopsIt(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	store.addOccurrence(2, "haeuser", map[string]string{"Number": "Plur"})
	enricher.err = errors.New("provider down")

	require.Error(t, reviewContextWork(worker))
	assert.Empty(t, store.exhausted)
}

func TestReviewContextWorkerDoesNotRecordExhaustionWhenThePageCapStopsTheRead(t *testing.T) {
	worker, store, _ := newReviewContextFixture()
	for i := range maxReviewContextPages + 1 {
		store.addOccurrence(int64(i+2), "haus"+string(rune('a'+i)), map[string]string{"Case": "x"})
	}
	// Every occurrence the capped read can reach is already assessed.
	for _, item := range store.occurrences[:maxReviewContextPages] {
		store.contexts = append(store.contexts, domain.ReviewContext{ProgressID: "p1", Agreement: domain.FluencyDisagrees, Reason: domain.FluencyReasonUndefendable, AnalysisRunID: item.AnalysisRunID, SentenceOrdinal: item.SentenceOrdinal, TokenOrdinal: item.TokenOrdinal})
	}

	require.NoError(t, reviewContextWork(worker))
	assert.Empty(t, store.exhausted, "occurrences remain beyond the page cap")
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

// A better-ranked form after the Started Book's Reading position is never
// chosen; the read sentence supplies the Review context instead (spec #3261).
func TestReviewContextWorkerPassesOverAnUnreadSentence(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	// A different form ranks first, but it lies in the Book's unread part.
	store.addOccurrence(2, "haeuser", map[string]string{"Case": "Nom", "Number": "Plur"})
	store.occurrences[1].BookStartOffset = 300
	// A later same-form sentence is already read, with different text from the
	// introduction.
	sentence := store.addOccurrence(3, "haus", nominative())
	store.occurrences[2].SentenceText = strings.Replace(sentence, "Anna", "Emma", 1)
	store.occurrences[2].BookStartOffset = 200
	store.unread = []domain.StudyUnreadPart{{BookID: otherBook, StartBookOffset: 250}}

	require.NoError(t, reviewContextWork(worker))
	require.Len(t, store.recorded, 1)
	assert.Equal(t, "haus", enricher.requests[0].TargetWord, "the unread different form is passed over")
	assert.Equal(t, int64(3), store.recorded[0].SentenceOrdinal, "the read sentence is used")
	assert.NotContains(t, enricher.requests[0].ExampleSentence, "haeuser")
}

// A Started Book with no placed anchor starts at offset zero, so none of its
// sentences supplies a Review context (spec #3261).
func TestReviewContextWorkerTreatsAStartedBookWithNoAnchorAsUnreadInFull(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	store.addOccurrence(2, "haeuser", map[string]string{"Case": "Nom", "Number": "Plur"})
	store.unread = []domain.StudyUnreadPart{{BookID: otherBook, StartBookOffset: 0}}

	require.NoError(t, reviewContextWork(worker))
	assert.Empty(t, enricher.requests, "the whole Book is unread")
	assert.Empty(t, store.recorded, "the word is not marked exhausted")
	assert.Empty(t, store.exhausted, "reading on frees the unread sentences")
}

// A word whose only passing candidates lie in an unread part gets no Review
// context and is reviewed in its introducing sentence; nothing is recorded
// against it, so a later job tries again once the Reading position moves.
func TestReviewContextWorkerLeavesAWordWithoutAContextWhenOnlyUnreadCandidatesPass(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	store.addOccurrence(2, "haeuser", map[string]string{"Case": "Nom", "Number": "Plur"})
	store.unread = []domain.StudyUnreadPart{{BookID: otherBook, StartBookOffset: 150}}

	require.NoError(t, reviewContextWork(worker))
	assert.Empty(t, enricher.requests, "no provider is asked about an unread sentence")
	assert.Empty(t, store.recorded, "nothing is stored, so the word is not exhausted")
	assert.Empty(t, store.exhausted, "reading on frees the unread sentence")
}

// Only a Started Book is restricted: a Book absent from the unread parts
// supplies a Review context as before (spec #3261).
func TestReviewContextWorkerRestrictsOnlyStartedBooks(t *testing.T) {
	worker, store, _ := newReviewContextFixture()
	store.addOccurrence(2, "haeuser", map[string]string{"Case": "Nom", "Number": "Plur"})
	store.unread = []domain.StudyUnreadPart{{BookID: readingBook, StartBookOffset: 0}}

	require.NoError(t, reviewContextWork(worker))
	require.Len(t, store.recorded, 1)
	assert.Equal(t, otherBook, store.recorded[0].BookID, "a Book not listed as unread is unrestricted")
}

func TestReviewContextWorkerPrefersAFormMetInReading(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	store.addOccurrence(2, "hausa", nominative())
	store.addOccurrence(3, "haeuser", map[string]string{"Number": "Plur", "Case": "Nom"})
	store.metForms = map[domain.LookupIdentity]domain.ReviewContextFormTimes{
		encounterIdentityOf(store.progress.StudyItem): {"haeuser": time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)},
	}

	require.NoError(t, reviewContextWork(worker))
	require.Len(t, enricher.requests, 1)
	assert.Equal(t, "haeuser", enricher.requests[0].TargetWord, "a met form Study has not shown is asked about first")
	require.Len(t, store.recorded, 1)
	assert.Equal(t, 1, store.recorded[0].RankingStep, "a met, unshown form is step 1")
}

func TestReviewContextWorkerAsksTheLatestEncounterSentenceFirst(t *testing.T) {
	worker, store, enricher := newReviewContextFixture()
	store.addOccurrence(2, "haeuser", map[string]string{"Number": "Plur", "Case": "Nom"})
	latestSentence := store.addOccurrence(3, "haeuser", map[string]string{"Number": "Plur", "Case": "Nom"})
	store.occurrences[2].SentenceText = strings.Replace(latestSentence, "Anna", "Emma", 1)
	earlier := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	later := earlier.Add(time.Hour)
	store.occurrences[1].LastMet = earlier
	store.occurrences[2].LastMet = later
	store.metForms = map[domain.LookupIdentity]domain.ReviewContextFormTimes{
		encounterIdentityOf(store.progress.StudyItem): {"haeuser": later},
	}

	require.NoError(t, reviewContextWork(worker))
	require.Len(t, enricher.requests, 1)
	assert.Equal(t, store.occurrences[2].SentenceText, enricher.requests[0].ExampleSentence,
		"two sentences of the same met form ask the sentence of the latest Encounter first")
}

func TestReviewContextWorkerTreatsAShownMetFormAsAnyOtherForm(t *testing.T) {
	worker, store, _ := newReviewContextFixture()
	store.addOccurrence(2, "haeuser", map[string]string{"Number": "Plur", "Case": "Nom"})
	metAt := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	store.metForms = map[domain.LookupIdentity]domain.ReviewContextFormTimes{
		encounterIdentityOf(store.progress.StudyItem): {"haeuser": metAt},
	}
	store.shownForms = domain.StudyEvidenceForms{
		store.progress.StudyItem: {"haeuser": metAt.Add(-time.Hour)},
	}

	require.NoError(t, reviewContextWork(worker))
	require.Len(t, store.recorded, 1)
	assert.Equal(t, 3, store.recorded[0].RankingStep, "a met form Study has shown is no longer step 1")
}

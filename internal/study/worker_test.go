package study

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	readingBook = "book-reading"
	otherBook   = "book-library"
	goodText    = "Das alte Haus steht am Ende der langen Strasse."
	otherText   = "Gestern habe ich ein sehr schoenes Haus am See gesehen."
)

type fakeStore struct {
	material domain.StudyMaterial
	// materials are other material records by ID: a refresh's replaced material.
	materials map[string]domain.StudyMaterial
	// priorities are the concordance priorities the search asked for.
	priorities []string
	// omitLookupCounts records each concordance read's OmitLookupCounts flag.
	omitLookupCounts []bool
	occurrences      []domain.ConcordanceResultOccurrence
	ready            *domain.StudyMaterialReadyContent
	unpreparable     string
	// omissionPin is the dictionary pin a no-dictionary-entry omission recorded.
	omissionPin string
	// occurrencesErr fails listing the occurrences an attempt saw.
	occurrencesErr error
	evidence       string
	// readingEvidence is the reading evidence recorded on a waiting item.
	readingEvidence string
	pagesRead       int
	// lemmaEncounterReads counts reads of a lemma lookup's Encounters, and
	// pagesWithEncounters the concordance pages asked with them.
	lemmaEncounterReads, pagesWithEncounters int
	// identityEncounterReads counts reads of one word's own Encounters, and
	// identityEncountersErr fails them.
	identityEncounterReads int
	identityEncountersErr  error
	tokens                 map[int64][]analyzer.Token
	// multiwords are the Multiword tokens of each sentence.
	multiwords map[int64][]analyzer.MultiwordToken
	// entities are the Named entities of each sentence.
	entities map[int64][]analyzer.NamedEntity
	// citations are the cited sections every sentence touches.
	citations []string
	retired   []domain.StudyOccurrenceRef
	// effective are sentences' tokens with the learner's decisions applied.
	effective map[int64][]analyzer.Token
	// idiomSentences are the sentences an Idiom's search finds.
	idiomSentences []persistence.StudyIdiomSentence
	// batches are the sizes of the sentence batches an Idiom's search loaded.
	batches []int
	// tierBook is the Book that earned the item's reading tier; "" for none.
	tierBook string
	// pinned is the occurrence a refresh is prepared from.
	pinned domain.ConcordanceResultOccurrence
	// pinnedErr fails reading the pinned occurrence.
	pinnedErr error
	// readText is the Read text a test configures. When nil, every Book the
	// test's occurrences, material and pinned occurrence name is read in full,
	// which keeps tests that do not care about the no-spoiler rule readable.
	readText []domain.StudyBookReadText
	// analyses are the language's current analyses, the other half of a waiting
	// item's reading evidence.
	analyses []domain.StudyAnalysisRef
	// readTextErr and analysesErr fail reading the waiting item's evidence, and
	// readingEvidenceErr fails recording it.
	readTextErr, analysesErr, readingEvidenceErr error
	// metExtra are met occurrence keys no current-analysis occurrence matches.
	metExtra []domain.EncounterOccurrenceKey
	// materialErr fails reading the job's record.
	materialErr error
	// held is whether the item is held now; heldErr fails reading it.
	held    bool
	heldErr error
	// deleted are the refreshes discarded; deleteErr fails discarding one.
	deleted   []string
	deleteErr error
	// mismatches are the occurrences the provider answered lemma_mismatch for
	// the word; listMismatchesErr and recordMismatchErr fail reading and
	// recording them.
	mismatches                           []domain.StudyOccurrenceRef
	listMismatchesErr, recordMismatchErr error
}

func (s *fakeStore) RecordStudyLemmaMismatch(_ context.Context, _ string, _ domain.StudyItem, occurrence domain.StudyOccurrenceRef) error {
	if s.recordMismatchErr != nil {
		return s.recordMismatchErr
	}
	s.mismatches = append(s.mismatches, occurrence)
	return nil
}

func (s *fakeStore) ListStudyLemmaMismatches(context.Context, string, domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	return slices.Clone(s.mismatches), s.listMismatchesErr
}

func (s *fakeStore) StudyItemHeld(context.Context, string, domain.StudyItem) (bool, error) {
	return s.held, s.heldErr
}

func (s *fakeStore) DeleteStudyRefresh(_ context.Context, _, id string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	s.deleted = append(s.deleted, id)
	return nil
}

func (s *fakeStore) StudyReadText(context.Context, string, string) ([]domain.StudyBookReadText, error) {
	if s.readTextErr != nil {
		return nil, s.readTextErr
	}
	if s.readText != nil {
		return s.readText, nil
	}
	return s.wholeBookReadText(), nil
}

// wholeBookReadText is every Book the test names, read in full: the default
// when a test configures no Read text.
func (s *fakeStore) wholeBookReadText() []domain.StudyBookReadText {
	seen := map[string]bool{}
	var readText []domain.StudyBookReadText
	add := func(bookID string) {
		if bookID == "" || seen[bookID] {
			return
		}
		seen[bookID] = true
		readText = append(readText, domain.StudyBookReadText{
			BookID: bookID,
			Ranges: []domain.StudyReadRange{{Start: 0, End: domain.StudyReadToEnd}},
		})
	}
	for _, occurrence := range s.occurrences {
		add(occurrence.BookID)
	}
	for _, sentence := range s.idiomSentences {
		add(sentence.BookID)
	}
	add(s.material.BookID)
	add(s.pinned.BookID)
	return readText
}

// readUntil is one Book's Read text up to, not including, end.
func readUntil(bookID string, end int64) domain.StudyBookReadText {
	return domain.StudyBookReadText{BookID: bookID, Ranges: []domain.StudyReadRange{{Start: 0, End: end}}}
}

// wholeBook is one Book's whole Read text.
func wholeBook(bookID string) domain.StudyBookReadText {
	return readUntil(bookID, domain.StudyReadToEnd)
}

func (s *fakeStore) StudyCurrentAnalyses(context.Context, string, string) ([]domain.StudyAnalysisRef, error) {
	return s.analyses, s.analysesErr
}

func (s *fakeStore) GetStudyPinnedOccurrence(context.Context, string, string, domain.StudyOccurrenceRef) (domain.ConcordanceResultOccurrence, error) {
	return s.pinned, s.pinnedErr
}

func (s *fakeStore) StudyTierBook(context.Context, string, domain.StudyItem) (string, error) {
	return s.tierBook, nil
}

func (s *fakeStore) ListStudyIdiomSentenceRefs(_ context.Context, _, _, _ string, words []string) ([]persistence.StudyIdiomSentenceRef, error) {
	var refs []persistence.StudyIdiomSentenceRef
	for _, sentence := range s.idiomSentences {
		if !sentenceCarriesEveryLookupWord(sentence, words) {
			continue
		}
		refs = append(refs, persistence.StudyIdiomSentenceRef{BookID: sentence.BookID, AnalysisRunID: sentence.AnalysisRunID, CorpusID: sentence.CorpusID, SentenceOrdinal: sentence.SentenceOrdinal})
	}
	return refs, nil
}

// sentenceCarriesEveryLookupWord mirrors ListStudyIdiomSentences: each lookup
// word must appear as a token's lower-case surface or effective lemma.
func sentenceCarriesEveryLookupWord(sentence persistence.StudyIdiomSentence, words []string) bool {
	if len(words) == 0 {
		return false
	}
	carried := make(map[string]bool, len(sentence.Effective)*2)
	for _, token := range sentence.Effective {
		carried[strings.ToLower(token.Surface)] = true
		carried[strings.ToLower(token.CanonicalLemma)] = true
	}
	for _, word := range words {
		if !carried[strings.ToLower(word)] {
			return false
		}
	}
	return true
}

func (s *fakeStore) LoadStudyIdiomSentences(_ context.Context, _ string, refs []persistence.StudyIdiomSentenceRef) ([]persistence.StudyIdiomSentence, error) {
	s.batches = append(s.batches, len(refs))
	var loaded []persistence.StudyIdiomSentence
	for _, ref := range refs {
		for _, sentence := range s.idiomSentences {
			if sentence.BookID == ref.BookID && sentence.SentenceOrdinal == ref.SentenceOrdinal {
				loaded = append(loaded, sentence)
			}
		}
	}
	return loaded, nil
}

func (s *fakeStore) ListRetiredStudyOccurrencesOfWord(context.Context, string, domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	return s.retired, nil
}

func (s *fakeStore) ListRetiredStudyOccurrences(context.Context, string, string) ([]domain.StudyOccurrenceRef, error) {
	return s.retired, nil
}

func (s *fakeStore) GetStudyMaterial(_ context.Context, _, id string) (domain.StudyMaterial, error) {
	if s.materialErr != nil {
		return domain.StudyMaterial{}, s.materialErr
	}
	if item, ok := s.materials[id]; ok {
		return item, nil
	}
	return s.material, nil
}

// ListVocabularyConcordance serves the occurrences one per page, so a word
// with many occurrences is read over many pages.
func (s *fakeStore) ListVocabularyConcordance(_ context.Context, _, _ string, lookup domain.ConcordanceLookup) (domain.ConcordanceResult, error) {
	s.priorities = append(s.priorities, lookup.Priority)
	s.omitLookupCounts = append(s.omitLookupCounts, lookup.OmitLookupCounts)
	if lookup.Page > len(s.occurrences) {
		return domain.ConcordanceResult{}, nil
	}
	s.pagesRead = lookup.Page
	occurrences := s.occurrences[lookup.Page-1 : lookup.Page]
	if lookup.Encounters != nil {
		// As the store does, a page asked with the lookup's Encounters marks
		// its met occurrences from them.
		s.pagesWithEncounters++
		occurrences = slices.Clone(occurrences)
		for index, occurrence := range occurrences {
			occurrences[index].LastMet = lookup.Encounters[fakeEncounterIdentity(lookup.Language, occurrence)].OccurrenceLast[fakeEncounterKey(occurrence)]
		}
	}
	return domain.ConcordanceResult{Occurrences: occurrences, HasNext: lookup.Page < len(s.occurrences)}, nil
}

func (s *fakeStore) ListCorpusSentences(_ context.Context, _, _ string, ordinals []int64) (map[int64]analyzer.Sentence, error) {
	result := map[int64]analyzer.Sentence{}
	for _, ordinal := range ordinals {
		sentence := analyzer.Sentence{Tokens: s.tokens[ordinal], Citations: s.citations, MultiwordTokens: s.multiwords[ordinal], Entities: s.entities[ordinal]}
		for _, occurrence := range s.occurrences {
			if occurrence.SentenceOrdinal == ordinal {
				sentence.Text = occurrence.SentenceText
				break
			}
		}
		result[ordinal] = sentence
	}
	return result, nil
}

// ListStudyEffectiveTokens serves the persisted tokens: the fake has no
// decisions, unless a test sets effective.
func (s *fakeStore) ListStudyEffectiveTokens(_ context.Context, _, _, _, _ string, ordinals []int64) (map[int64][]analyzer.Token, error) {
	result := map[int64][]analyzer.Token{}
	for _, ordinal := range ordinals {
		result[ordinal] = s.tokens[ordinal]
		if effective, ok := s.effective[ordinal]; ok {
			result[ordinal] = effective
		}
	}
	return result, nil
}

func (s *fakeStore) RecordStudyMaterialReady(_ context.Context, _, _ string, content domain.StudyMaterialReadyContent) error {
	s.ready = &content
	return nil
}

func (s *fakeStore) RecordStudyMaterialUnpreparable(_ context.Context, _, _, reason string) error {
	s.unpreparable = reason
	return nil
}

func (s *fakeStore) RecordStudyMaterialNoDictionaryEntry(_ context.Context, _, _, pin string) error {
	s.unpreparable, s.omissionPin = domain.StudyOmissionNoDictionaryEntry, pin
	return nil
}

func (s *fakeStore) ListStudyOccurrences(context.Context, string, domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	return nil, s.occurrencesErr
}

func (s *fakeStore) SetStudyMaterialEvidence(_ context.Context, _, _, evidence string) error {
	s.evidence = evidence
	return nil
}

func (s *fakeStore) SetStudyMaterialReadingEvidence(_ context.Context, _, _, evidence string) error {
	if s.readingEvidenceErr != nil {
		return s.readingEvidenceErr
	}
	s.readingEvidence = evidence
	return nil
}

type fakeEnricher struct {
	meaning enrichment.ContextualMeaning
	// answers, when set, are the contextual answers in request order; meaning
	// answers every request past them.
	answers  []enrichment.ContextualMeaning
	err      error
	requests []enrichment.Candidate
	// pass is the evidence-assisted pass answer, passErr its failure, and
	// passRequests and passages what the pass was sent.
	pass         enrichment.EvidenceAssistedMeaning
	passErr      error
	passRequests []enrichment.Candidate
	passages     []string
	// idiom is the idiom-card answer, idiomErr its failure, idiomCards what it
	// was sent.
	idiom      enrichment.ContextualMeaning
	idiomErr   error
	idiomCards []enrichment.IdiomCard
}

func (e *fakeEnricher) EnrichIdiomCard(_ context.Context, card enrichment.IdiomCard) (enrichment.ContextualMeaning, error) {
	e.idiomCards = append(e.idiomCards, card)
	return e.idiom, e.idiomErr
}

func (e *fakeEnricher) EnrichEvidenceAssistedPass(_ context.Context, candidate enrichment.Candidate, passage string) (enrichment.EvidenceAssistedMeaning, error) {
	e.passRequests = append(e.passRequests, candidate)
	e.passages = append(e.passages, passage)
	return e.pass, e.passErr
}

func (e *fakeEnricher) EnrichExternalContextual(_ context.Context, candidate enrichment.Candidate) (enrichment.ContextualMeaning, error) {
	e.requests = append(e.requests, candidate)
	if len(e.requests) <= len(e.answers) {
		return e.answers[len(e.requests)-1], e.err
	}
	return e.meaning, e.err
}

func occurrence(book, text string, ordinal int64) domain.ConcordanceResultOccurrence {
	return domain.ConcordanceResultOccurrence{
		Surface: "Haus", CanonicalLemma: "haus", EffectiveLemma: "haus", UPOS: "NOUN", SentenceText: text,
		BookID: book, AnalysisRunID: "run-" + book, CorpusID: "corpus-" + book, SentenceOrdinal: ordinal, BookStartOffset: ordinal * 100,
	}
}

func newWorker(store *fakeStore, enricher *fakeEnricher) *MaterialWorker {
	store.material = domain.StudyMaterial{ID: "m1", Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", State: domain.StudyMaterialPending}
	return &MaterialWorker{Store: store, Prefer: store, Settle: store, Enricher: enricher}
}

func work(w *MaterialWorker) error {
	id := "m1"
	if store, ok := w.Store.(*fakeStore); ok {
		id = store.material.ID
	}
	return w.Work(context.Background(), &river.Job[PrepareMaterialArgs]{Args: PrepareMaterialArgs{OwnerID: "owner", MaterialID: id}})
}

func resolved() enrichment.ContextualMeaning {
	return enrichment.ContextualMeaning{Gloss: "a building", SentenceTranslation: "The old house.", SentenceTranslationTargets: []string{"house"}}
}

func TestWorkChoosesFromTheWholeCorpusWithNoBookPreferred(t *testing.T) {
	store := &fakeStore{
		occurrences: []domain.ConcordanceResultOccurrence{occurrence(otherBook, goodText, 1), occurrence(readingBook, otherText, 2)},
	}
	enricher := &fakeEnricher{meaning: resolved()}
	require.NoError(t, work(newWorker(store, enricher)))

	require.NotNil(t, store.ready)
	assert.Equal(t, otherBook, store.ready.BookID, "the first page settles the choice; no Book is preferred")
	assert.Equal(t, goodText, store.ready.Sentence)
	assert.Equal(t, "a building", store.ready.Gloss)
	assert.Equal(t, []string{domain.ConcordancePriorityNone}, store.priorities, "the concordance is read with no Book first")
	require.Len(t, enricher.requests, 1)
	assert.Equal(t, "Haus", enricher.requests[0].TargetWord)
}

func TestWorkFallsBackToTheCorpusWhenTheTierBookHasNoPassingSentence(t *testing.T) {
	store := &fakeStore{
		tierBook:    readingBook,
		occurrences: []domain.ConcordanceResultOccurrence{occurrence(readingBook, "Haus.", 1), occurrence(otherBook, goodText, 2)},
	}
	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))
	require.NotNil(t, store.ready)
	assert.Equal(t, otherBook, store.ready.BookID, "the Corpus's best, when the tier Book has no sentence that passes")
	assert.Equal(t, goodText, store.ready.Sentence)
}

// A word that earned a reading tier is introduced in its tier Book's sentence
// when no met sentence is available (spec #3261, #3271).
func TestWorkPrefersTheTierBooksSentence(t *testing.T) {
	store := &fakeStore{
		tierBook:    readingBook,
		occurrences: []domain.ConcordanceResultOccurrence{occurrence(otherBook, goodText, 1), occurrence(readingBook, otherText, 2)},
	}
	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))
	require.NotNil(t, store.ready)
	assert.Equal(t, readingBook, store.ready.BookID, "the tier Book introduces the word")
	assert.Equal(t, otherText, store.ready.Sentence)
	assert.Equal(t, []string{readingBook, readingBook}, store.priorities, "the concordance is read with the tier Book first")
}

// A met sentence still wins over the tier Book (spec #3261, #3270, #3271).
func TestWorkPrefersAMetSentenceOverTheTierBook(t *testing.T) {
	met := occurrence(otherBook, goodText, 2)
	met.LastMet = time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)
	store := &fakeStore{
		tierBook: readingBook,
		occurrences: []domain.ConcordanceResultOccurrence{
			occurrence(readingBook, otherText, 1),
			met,
		},
	}
	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))
	require.NotNil(t, store.ready)
	assert.Equal(t, otherBook, store.ready.BookID, "the met sentence wins over the tier Book")
}

// Every Study sentence search reads its concordance without Lookup counts:
// new-word material and Review-context preparation (ADR 0194 §1, §5).
func TestStudyConcordanceReadsOmitLookupCounts(t *testing.T) {
	t.Parallel()
	t.Run("new-word material", func(t *testing.T) {
		t.Parallel()
		store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{occurrence(otherBook, goodText, 1)}}
		require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))
		require.NotEmpty(t, store.omitLookupCounts)
		assert.NotContains(t, store.omitLookupCounts, false, "a new-word read omits Lookup counts")
	})
	t.Run("Review-context preparation", func(t *testing.T) {
		t.Parallel()
		worker, store, _ := newReviewContextFixture()
		store.addOccurrence(2, "haeuser", map[string]string{"Number": "Plur", "Case": "Nom"})
		require.NoError(t, reviewContextWork(worker))
		require.NotEmpty(t, store.omitLookupCounts)
		assert.NotContains(t, store.omitLookupCounts, false, "a Review-context read omits Lookup counts")
	})
}

func TestWorkRecordsASentenceQualityOmissionWithoutCallingTheProvider(t *testing.T) {
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{occurrence(otherBook, "Haus.", 1)}}
	enricher := &fakeEnricher{meaning: resolved()}
	require.NoError(t, work(newWorker(store, enricher)))
	assert.Equal(t, domain.StudyOmissionSentenceQuality, store.unpreparable)
	assert.Nil(t, store.ready)
	assert.Empty(t, enricher.requests)
}

// A word is never introduced from outside Read text, even when that sentence
// ranks best; the search reads on to a sentence in Read text in another Book
// (spec #3261, #3349).
func TestWorkNeverIntroducesAWordFromOutsideReadText(t *testing.T) {
	store := &fakeStore{
		readText: []domain.StudyBookReadText{readUntil(readingBook, 100), wholeBook(otherBook)},
		occurrences: []domain.ConcordanceResultOccurrence{
			occurrence(readingBook, goodText, 2), // offset 200: outside Read text, and the better sentence
			occurrence(otherBook, otherText, 3),  // read
		},
	}
	enricher := &fakeEnricher{meaning: resolved()}
	require.NoError(t, work(newWorker(store, enricher)))
	require.NotNil(t, store.ready)
	assert.Equal(t, otherBook, store.ready.BookID, "the sentence outside Read text is passed over")
	assert.Equal(t, otherText, store.ready.Sentence)
	require.Len(t, enricher.requests, 1)
	assert.Equal(t, otherText, enricher.requests[0].ExampleSentence, "the provider never sees the sentence outside Read text")
}

// A Book with no Read text contributes no introducing sentence (spec #3261,
// #3349).
func TestWorkTreatsABookWithNoReadTextAsHavingNoSentence(t *testing.T) {
	store := &fakeStore{
		readText:    []domain.StudyBookReadText{{BookID: readingBook}},
		occurrences: []domain.ConcordanceResultOccurrence{occurrence(readingBook, goodText, 0)},
	}
	enricher := &fakeEnricher{meaning: resolved()}
	require.NoError(t, work(newWorker(store, enricher)))
	assert.Nil(t, store.ready)
	assert.Empty(t, store.unpreparable, "a sentence outside Read text does not make the word unpreparable")
	assert.Empty(t, enricher.requests)
}

// A word whose only passing sentences lie outside Read text waits and records
// the reading evidence it was tried against, so a later plan tries it again
// only when that evidence changes (spec #3261, issue #3314).
func TestWorkLeavesAWordWaitingWhenOnlySentencesOutsideReadTextPass(t *testing.T) {
	store := &fakeStore{
		readText:    []domain.StudyBookReadText{readUntil(readingBook, 100)},
		occurrences: []domain.ConcordanceResultOccurrence{occurrence(readingBook, goodText, 2)},
	}
	enricher := &fakeEnricher{meaning: resolved()}
	require.NoError(t, work(newWorker(store, enricher)))
	t.Run("the word is ready for neither a card nor an omission", func(t *testing.T) {
		require.Nil(t, store.ready)
		require.Empty(t, store.unpreparable, "the word is not recorded unpreparable")
		require.Empty(t, store.evidence, "no occurrence evidence is recorded")
	})
	t.Run("the reading evidence the attempt was made against is recorded", func(t *testing.T) {
		require.Equal(t, domain.StudyReadingEvidenceFingerprint(store.readText, nil), store.readingEvidence)
	})
	t.Run("no provider is asked", func(t *testing.T) {
		require.Empty(t, enricher.requests)
	})
}

// A word that waited outside Read text is tried again once a new counting span
// covers one of its sentences, because the reading evidence changed (spec
// #3349, ADR 0159 §6).
func TestWorkTriesAWaitingWordAgainWhenANewSpanCoversItsSentence(t *testing.T) {
	store := &fakeStore{
		readText:    []domain.StudyBookReadText{readUntil(readingBook, 100)},
		occurrences: []domain.ConcordanceResultOccurrence{occurrence(readingBook, goodText, 2)},
	}
	enricher := &fakeEnricher{meaning: resolved()}
	require.NoError(t, work(newWorker(store, enricher)))
	require.Nil(t, store.ready, "the sentence is not Read text yet")
	require.NotEmpty(t, store.readingEvidence, "the waiting attempt records the evidence it was tried against")

	// A new span covers the sentence, so the waiting item's evidence changed.
	store.readText = []domain.StudyBookReadText{readUntil(readingBook, 300)}
	require.NoError(t, work(newWorker(store, enricher)))

	require.NotNil(t, store.ready, "the covered sentence is used on the next attempt")
	assert.Equal(t, goodText, store.ready.Sentence)
}

// The tier Book's preference holds only over its already-read part.
func TestWorkPrefersTheTierBookOnlyFromItsReadPart(t *testing.T) {
	store := &fakeStore{
		tierBook: readingBook,
		readText: []domain.StudyBookReadText{readUntil(readingBook, 100), wholeBook(otherBook)},
		occurrences: []domain.ConcordanceResultOccurrence{
			occurrence(readingBook, goodText, 2), // offset 200: outside Read text
			occurrence(otherBook, otherText, 3),  // read
		},
	}
	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))
	require.NotNil(t, store.ready)
	assert.Equal(t, otherBook, store.ready.BookID, "the tier Book's sentence outside Read text is not used")
}

func TestWorkRecordsAMeaningOmission(t *testing.T) {
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{occurrence(otherBook, goodText, 1)}}
	enricher := &fakeEnricher{meaning: enrichment.ContextualMeaning{SentenceTranslation: "The house.", UnresolvedKind: enrichment.ContextualGlossUnresolvedLemmaMismatch, UnresolvedReason: "another word"}}
	require.NoError(t, work(newWorker(store, enricher)))
	assert.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)
	assert.Equal(t, domain.StudyEvidenceFingerprint(nil), store.evidence, "the occurrences the attempt saw are recorded with the omission")
}

func TestWorkNeverRecordsAProviderOmission(t *testing.T) {
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{occurrence(otherBook, goodText, 1)}}

	err := work(newWorker(store, &fakeEnricher{err: errors.New("provider unavailable")}))
	require.Error(t, err)
	assert.Empty(t, store.evidence, "a provider omission records nothing")
	assert.Empty(t, store.unpreparable)
	assert.Nil(t, store.ready)

	err = work(newWorker(store, &fakeEnricher{err: enrichment.ErrExternalNotConfigured}))
	var snooze *rivertype.JobSnoozeError
	require.ErrorAs(t, err, &snooze, "a missing provider waits instead of failing or omitting")
	assert.Empty(t, store.unpreparable)
	assert.Nil(t, store.ready)
}

func TestWorkIgnoresSettledMaterial(t *testing.T) {
	store := &fakeStore{}
	worker := newWorker(store, &fakeEnricher{})
	store.material.State = domain.StudyMaterialReady
	require.NoError(t, work(worker))
	assert.Nil(t, store.ready)
	assert.Empty(t, store.unpreparable)
}

func TestWorkLeavesPreparedMaterialUnchanged(t *testing.T) {
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{occurrence(readingBook, otherText, 1)}}
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})
	store.material.State = domain.StudyMaterialReady
	require.NoError(t, work(worker))
	assert.Nil(t, store.ready, "ready material is not prepared again")
	assert.Empty(t, store.priorities)
}

func TestWorkSearchesPastTheFirstPagesForAQualifyingSentence(t *testing.T) {
	var occurrences []domain.ConcordanceResultOccurrence
	for ordinal := int64(1); ordinal <= 40; ordinal++ {
		occurrences = append(occurrences, occurrence(otherBook, "Haus.", ordinal))
	}
	occurrences = append(occurrences, occurrence(otherBook, goodText, 41))
	store := &fakeStore{occurrences: occurrences}
	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))
	require.NotNil(t, store.ready, "a qualifying sentence past the first pages is found")
	assert.Equal(t, goodText, store.ready.Sentence)
	assert.Empty(t, store.unpreparable)
}

func TestWorkStopsReadingOnceAPageHasAnAcceptedSentence(t *testing.T) {
	var occurrences []domain.ConcordanceResultOccurrence
	for ordinal := int64(1); ordinal <= 30; ordinal++ {
		occurrences = append(occurrences, occurrence(otherBook, goodText, ordinal))
	}
	store := &fakeStore{occurrences: occurrences}
	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))
	require.NotNil(t, store.ready)
	assert.Equal(t, 1, store.pagesRead, "the search stops at the first page with an accepted sentence")
}

func TestWorkRecordsASentenceQualityOmissionOnlyWhenEvidenceIsExhausted(t *testing.T) {
	var occurrences []domain.ConcordanceResultOccurrence
	for ordinal := int64(1); ordinal <= 12; ordinal++ {
		occurrences = append(occurrences, occurrence(otherBook, "Haus.", ordinal))
	}
	store := &fakeStore{occurrences: occurrences}
	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))
	assert.Equal(t, 12, store.pagesRead, "every page is read before the word is given up on")
	assert.Equal(t, domain.StudyOmissionSentenceQuality, store.unpreparable)
}

func TestWorkUsesOnlyOccurrencesOfTheFullIdentity(t *testing.T) {
	// Each seeded sentence passes the gate; only the target token's lexical
	// discriminator differs.
	seeded := func(discriminator string) testutil.SeededSentence {
		return testutil.GatePassingSentence("de", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", LexicalDiscriminator: discriminator})
	}
	build := func(ordinal int64, discriminator string, corrected bool) (domain.ConcordanceResultOccurrence, []analyzer.Token) {
		sentence := seeded(discriminator)
		item := occurrence(otherBook, sentence.Text, ordinal)
		item.Surface, item.TokenOrdinal, item.Corrected = "haus", int64(len(sentence.Tokens)-1), corrected
		return item, sentence.Tokens
	}
	other, otherTokens := build(1, "morpheus:1", false)
	corrected, correctedTokens := build(2, "morpheus:2", true)
	wanted, wantedTokens := build(3, "morpheus:2", false)
	store := &fakeStore{
		occurrences: []domain.ConcordanceResultOccurrence{other, corrected, wanted},
		tokens:      map[int64][]analyzer.Token{1: otherTokens, 2: correctedTokens, 3: wantedTokens},
	}
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})
	store.material.LexicalDiscriminator = "morpheus:2"
	require.NoError(t, work(worker))
	require.NotNil(t, store.ready)
	assert.EqualValues(t, 3, store.ready.SentenceOrdinal, "another discriminator's sentence, and a corrected occurrence (which carries none), are not this word's")
}

// A separable verb's particle is never a word's Representative sentence, even
// when it appears first; a free-adverb use of the same surface is chosen
// instead (ADR 0180 §1, spec #4401).
func TestWorkNeverChoosesASeparableParticle(t *testing.T) {
	// The particle is the sentence's first token, so its dependency is read at
	// ordinal zero.
	const particleText = "Fort steht Anna nicht mit dem Haus."
	particleTokens := []analyzer.Token{
		{Surface: "Fort", RawLemma: "fort", CanonicalLemma: "fort", UPOS: "ADV", Dependency: domain.SeparablePrefixDependency, Head: 1, Location: analyzer.SourceLocation{StartOffset: 0, EndOffset: 4}},
		{Surface: "steht", RawLemma: "stehen", CanonicalLemma: "stehen", UPOS: "VERB", Dependency: "root", Head: 1, Morphology: map[string]string{"VerbForm": "Fin", "Mood": "Ind", "Tense": "Pres", "Number": "Sing", "Person": "3"}, Location: analyzer.SourceLocation{StartOffset: 5, EndOffset: 10}},
		{Surface: "Anna", RawLemma: "Anna", CanonicalLemma: "Anna", UPOS: "PROPN", Dependency: "nsubj", Head: 1, Location: analyzer.SourceLocation{StartOffset: 11, EndOffset: 15}},
		{Surface: "nicht", RawLemma: "nicht", CanonicalLemma: "nicht", UPOS: "PART", Dependency: "advmod", Head: 1, Location: analyzer.SourceLocation{StartOffset: 16, EndOffset: 21}},
		{Surface: "mit", RawLemma: "mit", CanonicalLemma: "mit", UPOS: "ADP", Dependency: "case", Head: 6, Location: analyzer.SourceLocation{StartOffset: 22, EndOffset: 25}},
		{Surface: "dem", RawLemma: "der", CanonicalLemma: "der", UPOS: "DET", Dependency: "det", Head: 6, Location: analyzer.SourceLocation{StartOffset: 26, EndOffset: 29}},
		{Surface: "Haus", RawLemma: "haus", CanonicalLemma: "haus", UPOS: "NOUN", Dependency: "obl", Head: 1, Location: analyzer.SourceLocation{StartOffset: 30, EndOffset: 34}},
		{Surface: ".", RawLemma: ".", CanonicalLemma: ".", UPOS: "PUNCT", Dependency: "punct", Head: 1, Location: analyzer.SourceLocation{StartOffset: 34, EndOffset: 35}},
	}
	freeSentence := testutil.GatePassingSentence("de", testutil.CorpusWord{Lemma: "fort", UPOS: "ADV"})
	freeTarget := len(freeSentence.Tokens) - 1
	freeSentence.Tokens[freeTarget].Dependency = "advmod"
	build := func(ordinal int64, text string, target int) domain.ConcordanceResultOccurrence {
		item := occurrence(otherBook, text, ordinal)
		item.Surface, item.CanonicalLemma, item.EffectiveLemma, item.UPOS = "fort", "fort", "fort", "ADV"
		item.TokenOrdinal = int64(target)
		return item
	}
	store := &fakeStore{
		occurrences: []domain.ConcordanceResultOccurrence{
			build(1, particleText, 0),
			build(2, freeSentence.Text, freeTarget),
		},
		tokens: map[int64][]analyzer.Token{1: particleTokens, 2: freeSentence.Tokens},
	}
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})
	store.material.Language, store.material.CanonicalLemma, store.material.UPOS = "de", "fort", "ADV"
	require.NoError(t, work(worker))
	require.NotNil(t, store.ready, "omission %q", store.unpreparable)
	assert.EqualValues(t, 2, store.ready.SentenceOrdinal, "the particle occurrence is skipped in favour of the free adverb")
}

// A word whose only occurrences are separable particles records the
// sentence-quality omission without calling the provider; a skipped particle is
// not treated as lying outside Read text (spec #4401).
func TestWorkRecordsAnOmissionWhenEveryOccurrenceIsAParticle(t *testing.T) {
	sentence := testutil.GatePassingSentence("de", testutil.CorpusWord{Lemma: "fort", UPOS: "ADV"})
	target := len(sentence.Tokens) - 1
	sentence.Tokens[target].Dependency = domain.SeparablePrefixDependency
	only := occurrence(otherBook, sentence.Text, 1)
	only.Surface, only.CanonicalLemma, only.EffectiveLemma, only.UPOS, only.TokenOrdinal = "fort", "fort", "fort", "ADV", int64(target)
	store := &fakeStore{
		occurrences: []domain.ConcordanceResultOccurrence{only},
		tokens:      map[int64][]analyzer.Token{1: sentence.Tokens},
		readText:    []domain.StudyBookReadText{readUntil(otherBook, 100)},
	}
	enricher := &fakeEnricher{meaning: resolved()}
	worker := newWorker(store, enricher)
	store.material.Language, store.material.CanonicalLemma, store.material.UPOS = "de", "fort", "ADV"
	require.NoError(t, work(worker))
	assert.Nil(t, store.ready)
	assert.Equal(t, domain.StudyOmissionSentenceQuality, store.unpreparable, "the word has no suitable sentence, rather than waiting for Read text")
	assert.Empty(t, store.readingEvidence, "a particle does not count as lying outside Read text")
	assert.Empty(t, enricher.requests, "the provider is not called")
}

func TestWorkNeverChoosesARetiredOccurrence(t *testing.T) {
	retired := occurrence(readingBook, goodText, 1)
	store := &fakeStore{
		occurrences: []domain.ConcordanceResultOccurrence{retired, occurrence(otherBook, otherText, 2)},
		retired:     []domain.StudyOccurrenceRef{retired.StudyRef()},
	}
	enricher := &fakeEnricher{meaning: resolved()}
	require.NoError(t, work(newWorker(store, enricher)))
	require.NotNil(t, store.ready)
	assert.Equal(t, otherBook, store.ready.BookID, "the reported sentence is passed over for another one, though it is the earlier one")
	assert.Equal(t, otherText, store.ready.Sentence)
	require.Len(t, enricher.requests, 1)
	assert.Equal(t, otherText, enricher.requests[0].ExampleSentence, "the provider never sees the retired sentence")
}

func TestWorkRecordsAnOmissionWhenEveryRemainingOccurrenceIsRetired(t *testing.T) {
	only := occurrence(otherBook, goodText, 1)
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{only}, retired: []domain.StudyOccurrenceRef{only.StudyRef()}}
	enricher := &fakeEnricher{meaning: resolved()}
	require.NoError(t, work(newWorker(store, enricher)))
	assert.Nil(t, store.ready)
	assert.Equal(t, domain.StudyOmissionSentenceQuality, store.unpreparable, "the word is unpreparable, and withdrawn as having no suitable context")
	assert.Empty(t, enricher.requests, "no provider call for a retired sentence")
}

func TestWorkSkipsEveryTokenOfARetiredSentence(t *testing.T) {
	// The reported sentence holds the word twice: the other token is retired too.
	reported := occurrence(otherBook, goodText, 3)
	reported.TokenOrdinal = 2
	sameSentence := occurrence(otherBook, goodText, 3)
	sameSentence.TokenOrdinal = 6
	other := occurrence(otherBook, otherText, 4)
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{sameSentence, other}, retired: []domain.StudyOccurrenceRef{reported.StudyRef()}}
	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))
	require.NotNil(t, store.ready)
	assert.EqualValues(t, 4, store.ready.SentenceOrdinal, "the sentence is retired for the word, not only the reported token")
}

func TestWorkKeepsASentenceRetiredInTheRunAnAnalysisUpdateCarriedItTo(t *testing.T) {
	// The store resolves the report to the sentence in the current run as well.
	reportedOld := domain.StudyOccurrenceRef{BookID: otherBook, AnalysisRunID: "run-1", CorpusID: "corpus-1", SentenceOrdinal: 7, TokenOrdinal: 2}
	moved := occurrence(otherBook, goodText, 3)
	other := occurrence(otherBook, otherText, 4)
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{moved, other}, retired: []domain.StudyOccurrenceRef{reportedOld, moved.StudyRef()}}
	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))
	require.NotNil(t, store.ready)
	assert.EqualValues(t, 4, store.ready.SentenceOrdinal)
}

func TestReadReadingEvidenceReportsStoreErrors(t *testing.T) {
	t.Parallel()
	t.Run("the Read text fails", func(t *testing.T) {
		t.Parallel()
		store := &fakeStore{readTextErr: errors.New("Read text unavailable")}
		_, err := readReadingEvidence(context.Background(), store, "owner", "de")
		require.EqualError(t, err, "Read text unavailable")
	})
	t.Run("the current analyses fail", func(t *testing.T) {
		t.Parallel()
		store := &fakeStore{analysesErr: errors.New("analyses unavailable")}
		_, err := readReadingEvidence(context.Background(), store, "owner", "de")
		require.EqualError(t, err, "analyses unavailable")
	})
}

// readTextFailureStore is the preparation seam with its Read text read failing.
type readTextFailureStore struct{ materialPreparationStore }

func (readTextFailureStore) StudyReadText(context.Context, string, string) ([]domain.StudyBookReadText, error) {
	return nil, errors.New("Read text unavailable")
}

// pinnedOccurrenceFailureStore is the preparation seam with its pinned
// occurrence read failing.
type pinnedOccurrenceFailureStore struct{ materialPreparationStore }

func (pinnedOccurrenceFailureStore) GetStudyPinnedOccurrence(context.Context, string, string, domain.StudyOccurrenceRef) (domain.ConcordanceResultOccurrence, error) {
	return domain.ConcordanceResultOccurrence{}, errors.New("pinned unavailable")
}

func TestSentenceForReportsAReadingEvidenceError(t *testing.T) {
	t.Parallel()
	worker := &MaterialWorker{Store: readTextFailureStore{}}
	_, _, _, _, err := worker.sentenceFor(context.Background(), "owner", domain.StudyMaterial{
		StudyItem: domain.WordItem("de", "haus", "NOUN", ""), State: domain.StudyMaterialPending,
	}, nil)
	require.EqualError(t, err, "Read text unavailable")
}

func TestSentenceForReportsAPinnedOccurrenceError(t *testing.T) {
	t.Parallel()
	worker := &MaterialWorker{Store: pinnedOccurrenceFailureStore{}}
	_, _, _, _, err := worker.sentenceFor(context.Background(), "owner", domain.StudyMaterial{
		ID: "refresh", RefreshOfID: "material", StudyItem: domain.WordItem("de", "haus", "NOUN", ""), State: domain.StudyMaterialPending,
	}, nil)
	require.EqualError(t, err, "pinned unavailable")
}

// readingEvidenceFailureStore is the settlement seam with its reading-evidence
// write failing.
type readingEvidenceFailureStore struct{ materialSettlementStore }

func (readingEvidenceFailureStore) SetStudyMaterialReadingEvidence(context.Context, string, string, string) error {
	return errors.New("write unavailable")
}

func TestRecordReadingEvidenceReportsAStoreError(t *testing.T) {
	t.Parallel()
	worker := &MaterialWorker{Settle: readingEvidenceFailureStore{}}
	err := worker.recordReadingEvidence(context.Background(), "owner", domain.StudyMaterial{ID: "m1"}, readingEvidence{})
	require.EqualError(t, err, "write unavailable")
}

// A worker with no dependencies reports a configuration failure rather than
// panicking.
func TestMaterialWorkersRequireConfiguration(t *testing.T) {
	t.Parallel()
	require.Error(t, (&MaterialWorker{}).Work(context.Background(), nil))
}

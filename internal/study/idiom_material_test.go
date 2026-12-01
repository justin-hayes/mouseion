package study

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// idiomSentence is a candidate sentence of "mit dem haus": the seeded sentence
// whose preposition is the given three-letter word, in the book at the ordinal.
func idiomSentence(book string, ordinal int64, preposition string) persistence.StudyIdiomSentence {
	seeded := testutil.GatePassingSentence("de", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"})
	seeded.Text = strings.Replace(seeded.Text, "mit", preposition, 1)
	seeded.Tokens[3].Surface, seeded.Tokens[3].RawLemma, seeded.Tokens[3].CanonicalLemma = preposition, preposition, preposition
	return persistence.StudyIdiomSentence{
		BookID: book, AnalysisRunID: "run-" + book, CorpusID: "corpus-" + book, SentenceOrdinal: ordinal,
		BookStartOffset: ordinal * 100,
		Sentence:        analyzer.Sentence{Text: seeded.Text, Tokens: seeded.Tokens},
		Effective:       seeded.Tokens,
	}
}

func newIdiomWorker(store *fakeStore, enricher *fakeEnricher) *MaterialWorker {
	worker := newWorker(store, enricher)
	store.material = domain.StudyMaterial{ID: "m1", StudyItem: domain.IdiomItem("de", "mit dem haus"), State: domain.StudyMaterialPending}
	worker.Idioms = switchOn(&fakeIdiomIndex{entries: []idiom.Entry{mitDemHaus()}})
	return worker
}

func confirmedIdiom() enrichment.ContextualMeaning {
	return enrichment.ContextualMeaning{Gloss: "at home", CitedSenseIDs: []string{"test/mit dem haus/1"}, SentenceTranslation: "At home it is old.", SentenceTranslationTargets: []string{"at home"}}
}

func TestWorkIdiomStoresTheConfirmedGlossAndTheMatchedWords(t *testing.T) {
	store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(otherBook, 1, "mit"), idiomSentence(readingBook, 2, "mit")}}
	enricher := &fakeEnricher{idiom: confirmedIdiom()}
	require.NoError(t, work(newIdiomWorker(store, enricher)))

	require.NotNil(t, store.ready)
	assert.Equal(t, otherBook, store.ready.BookID, "no Book is preferred: the ranking decides, and the earlier sentence wins a tie")
	assert.Equal(t, int64(1), store.ready.SentenceOrdinal)
	assert.Equal(t, "at home", store.ready.Gloss)
	assert.Equal(t, "mit dem haus", strings.ToLower(store.ready.TargetWord), "the matched surface forms, joined by a space")
	assert.Equal(t, []int{3, 4, 5}, store.ready.MatchedTokenOrdinals)
	assert.Equal(t, int64(3), store.ready.TokenOrdinal, "the first matched word")
	require.Len(t, enricher.idiomCards, 1, "one request")
	assert.Equal(t, "mit dem haus", enricher.idiomCards[0].Headword)
	assert.Len(t, enricher.idiomCards[0].MatchedForms, 3)
	assert.Empty(t, enricher.requests, "the word contract is not used")
}

// A Named entity is never an Idiom: a sentence whose matched words lie inside
// an entity span is skipped, and one outside any span is prepared instead.
func TestWorkIdiomSkipsAMatchInsideANamedEntity(t *testing.T) {
	inside := idiomSentence(otherBook, 1, "mit")
	inside.Sentence.Entities = []analyzer.NamedEntity{{FirstWord: 3, LastWord: 5, Type: analyzer.NamedEntityPerson}}
	outside := idiomSentence(readingBook, 2, "mit")
	store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{inside, outside}}
	enricher := &fakeEnricher{idiom: confirmedIdiom()}

	require.NoError(t, work(newIdiomWorker(store, enricher)))

	require.NotNil(t, store.ready)
	assert.Equal(t, readingBook, store.ready.BookID, "the match outside the entity is the usable sentence")
	assert.Equal(t, int64(2), store.ready.SentenceOrdinal)
}

func TestWorkIdiomPrefersTheBoostBooksSentence(t *testing.T) {
	// The Corpus's earlier sentence would win a tie; the Boost's Book wins instead.
	store := &fakeStore{boostBook: readingBook, idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(otherBook, 1, "mit"), idiomSentence(readingBook, 2, "mit")}}
	require.NoError(t, work(newIdiomWorker(store, &fakeEnricher{idiom: confirmedIdiom()})))
	require.NotNil(t, store.ready)
	assert.Equal(t, readingBook, store.ready.BookID)
	assert.Equal(t, int64(2), store.ready.SentenceOrdinal)
}

func TestWorkIdiomReadsTheBoostBooksSentencesBeforeTheBoundOnSentencesRead(t *testing.T) {
	var sentences []persistence.StudyIdiomSentence
	for ordinal := int64(1); ordinal <= 2*maxIdiomChoices; ordinal++ {
		sentences = append(sentences, idiomSentence(otherBook, ordinal, "mit"))
	}
	sentences = append(sentences, idiomSentence(readingBook, 500, "mit"))
	store := &fakeStore{boostBook: readingBook, idiomSentences: sentences}
	require.NoError(t, work(newIdiomWorker(store, &fakeEnricher{idiom: confirmedIdiom()})))
	require.NotNil(t, store.ready)
	assert.Equal(t, readingBook, store.ready.BookID, "a Boost Book sentence far down the list is still read")
}

func TestWorkIdiomFallsBackToTheCorpusWhenTheBoostBookHasNoUsableSentence(t *testing.T) {
	store := &fakeStore{boostBook: readingBook, idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(readingBook, 1, "auf"), idiomSentence(otherBook, 2, "mit")}}
	require.NoError(t, work(newIdiomWorker(store, &fakeEnricher{idiom: confirmedIdiom()})))
	require.NotNil(t, store.ready)
	assert.Equal(t, otherBook, store.ready.BookID)
}

func TestWorkIdiomSkipsRetiredSentencesAndSentencesTheMatcherRejects(t *testing.T) {
	retired := idiomSentence(readingBook, 1, "mit")
	other := idiomSentence(otherBook, 2, "mit")
	notAnIdiom := idiomSentence(readingBook, 3, "auf")
	store := &fakeStore{
		idiomSentences: []persistence.StudyIdiomSentence{retired, notAnIdiom, other},
		retired:        []domain.StudyOccurrenceRef{{BookID: readingBook, AnalysisRunID: "run-" + readingBook, CorpusID: "corpus-" + readingBook, SentenceOrdinal: 1}},
	}
	require.NoError(t, work(newIdiomWorker(store, &fakeEnricher{idiom: confirmedIdiom()})))
	require.NotNil(t, store.ready)
	assert.Equal(t, otherBook, store.ready.BookID)
}

func TestWorkIdiomMatchesOnEffectiveLemmas(t *testing.T) {
	sentence := idiomSentence(otherBook, 1, "mit")
	// The persisted lemma of "haus" says another word; a correction made it "haus".
	sentence.Sentence.Tokens = append([]analyzer.Token(nil), sentence.Effective...)
	sentence.Sentence.Tokens[5].CanonicalLemma, sentence.Sentence.Tokens[5].Surface = "x", "x"
	sentence.Effective = append([]analyzer.Token(nil), sentence.Effective...)
	sentence.Effective[5].CanonicalLemma = "haus"
	store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{sentence}}
	require.NoError(t, work(newIdiomWorker(store, &fakeEnricher{idiom: confirmedIdiom()})))
	require.NotNil(t, store.ready, "the corrected lemma makes the candidate")
}

func TestWorkIdiomRecordsItsReasonWhenTheProviderDoesNotConfirm(t *testing.T) {
	for name, tc := range map[string]struct {
		kind   enrichment.ContextualGlossUnresolvedKind
		reason string
	}{
		"literal use": {enrichment.ContextualGlossUnresolvedLiteralUse, domain.StudyOmissionLiteralUse},
		"ambiguous":   {enrichment.ContextualGlossUnresolvedAmbiguous, domain.StudyOmissionMeaning},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(otherBook, 1, "mit")}}
			enricher := &fakeEnricher{idiom: enrichment.ContextualMeaning{SentenceTranslation: "At home.", UnresolvedKind: tc.kind, UnresolvedReason: "no"}}
			require.NoError(t, work(newIdiomWorker(store, enricher)))
			assert.Equal(t, tc.reason, store.unpreparable)
			assert.Nil(t, store.ready)
		})
	}
}

func TestWorkIdiomWithNoUsableSentenceCallsNoProvider(t *testing.T) {
	for name, sentences := range map[string][]persistence.StudyIdiomSentence{
		"none":            nil,
		"matcher rejects": {idiomSentence(otherBook, 1, "auf")},
		"only a fragment": {func() persistence.StudyIdiomSentence {
			s := idiomSentence(otherBook, 1, "mit")
			s.Sentence.Text = "Haus."
			return s
		}()},
		"all quality fail": {func() persistence.StudyIdiomSentence {
			s := idiomSentence(otherBook, 1, "mit")
			s.Sentence.Text = "x"
			return s
		}()},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{idiomSentences: sentences}
			enricher := &fakeEnricher{idiom: confirmedIdiom()}
			require.NoError(t, work(newIdiomWorker(store, enricher)))
			assert.Equal(t, domain.StudyOmissionSentenceQuality, store.unpreparable)
			assert.Empty(t, enricher.idiomCards)
		})
	}
}

func TestWorkIdiomNeverRecordsAProviderOmission(t *testing.T) {
	store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(otherBook, 1, "mit")}}
	require.Error(t, work(newIdiomWorker(store, &fakeEnricher{idiomErr: errors.New("provider unavailable")})))
	assert.Empty(t, store.unpreparable)
	assert.Nil(t, store.ready)

	err := work(newIdiomWorker(store, &fakeEnricher{idiomErr: enrichment.ErrExternalNotConfigured}))
	var snooze *rivertype.JobSnoozeError
	require.ErrorAs(t, err, &snooze)
	assert.Empty(t, store.unpreparable)
}

func TestWorkIdiomPreparesNothingWhileTheSwitchIsOff(t *testing.T) {
	for name, idioms := range map[string]*IdiomAvoidance{
		"no switch":         nil,
		"language disabled": {Index: &fakeIdiomIndex{entries: []idiom.Entry{mitDemHaus()}}, Enabled: func(string) bool { return false }},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(otherBook, 1, "mit")}}
			enricher := &fakeEnricher{idiom: confirmedIdiom()}
			worker := newIdiomWorker(store, enricher)
			worker.Idioms = idioms
			require.NoError(t, worker.Work(context.Background(), &river.Job[PrepareMaterialArgs]{Args: PrepareMaterialArgs{OwnerID: "owner", MaterialID: "m1"}}))
			assert.Nil(t, store.ready)
			assert.Empty(t, store.unpreparable)
			assert.Empty(t, enricher.idiomCards)
		})
	}
}

func TestWorkIdiomTriesTheNextSentenceWhenTheBestIsLiteral(t *testing.T) {
	store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(otherBook, 1, "mit"), idiomSentence(otherBook, 2, "mit")}}
	enricher := &fakeEnricher{idiom: enrichment.ContextualMeaning{SentenceTranslation: "x", UnresolvedKind: enrichment.ContextualGlossUnresolvedLiteralUse, UnresolvedReason: "no"}}
	require.NoError(t, work(newIdiomWorker(store, enricher)))
	assert.Len(t, enricher.idiomCards, 2, "every candidate sentence is asked before the Idiom is given up")
	assert.Equal(t, domain.StudyOmissionLiteralUse, store.unpreparable)
}

func TestWorkIdiomStoresTheCitedSense(t *testing.T) {
	store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(otherBook, 1, "mit")}}
	require.NoError(t, work(newIdiomWorker(store, &fakeEnricher{idiom: confirmedIdiom()})))
	require.NotNil(t, store.ready)
	assert.Equal(t, domain.StudyCitations{SenseIDs: []string{"test/mit dem haus/1"}, EntryIDs: []string{"mit dem haus"}, DictionaryPin: "test/1"}, store.ready.Cited)
	assert.True(t, store.ready.Cited.ReadyValid())
}

func TestWorkIdiomWithoutACitedSenseIsNotConfirmed(t *testing.T) {
	store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(otherBook, 1, "mit")}}
	answer := confirmedIdiom()
	answer.CitedSenseIDs = nil
	require.NoError(t, work(newIdiomWorker(store, &fakeEnricher{idiom: answer})))
	assert.Nil(t, store.ready)
	assert.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)
}

func TestWorkIdiomMissingFromTheDictionaryIsRecordedAgainstTheIndexVersion(t *testing.T) {
	store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(otherBook, 1, "mit")}}
	worker := newIdiomWorker(store, &fakeEnricher{idiom: confirmedIdiom()})
	worker.Idioms = switchOn(&fakeIdiomIndex{})
	worker.Idioms.IndexVersion = "v7"
	require.NoError(t, work(worker))
	assert.Equal(t, domain.StudyOmissionNoDictionaryEntry, store.unpreparable)
	assert.Equal(t, "v7", store.omissionPin)
}

func TestWorkIdiomFindsAUsableSentencePastTheFirstBatch(t *testing.T) {
	var sentences []persistence.StudyIdiomSentence
	for ordinal := int64(1); ordinal <= idiomBatch+20; ordinal++ {
		sentences = append(sentences, idiomSentence(otherBook, ordinal, "auf")) // the words are there, the Idiom is not
	}
	sentences = append(sentences, idiomSentence(otherBook, idiomBatch+21, "mit"))
	store := &fakeStore{idiomSentences: sentences}
	require.NoError(t, work(newIdiomWorker(store, &fakeEnricher{idiom: confirmedIdiom()})))
	require.NotNil(t, store.ready, "an Idiom with a candidate is not given up on because the early sentences miss")
	assert.Equal(t, int64(idiomBatch+21), store.ready.SentenceOrdinal)
	assert.Empty(t, store.unpreparable)
}

func TestWorkIdiomStopsReadingOnceItHasEnoughSentences(t *testing.T) {
	var sentences []persistence.StudyIdiomSentence
	for ordinal := int64(1); ordinal <= 3*idiomBatch; ordinal++ {
		sentences = append(sentences, idiomSentence(otherBook, ordinal, "mit"))
	}
	store := &fakeStore{idiomSentences: sentences}
	require.NoError(t, work(newIdiomWorker(store, &fakeEnricher{idiom: confirmedIdiom()})))
	assert.Equal(t, []int{idiomBatch}, store.batches)
}

func TestIdiomOmissionsAreComparedWithTheIndexVersion(t *testing.T) {
	service := (&Service{}).WithIdioms(&IdiomAvoidance{IndexVersion: " v7 "})
	assert.Equal(t, "v7", service.pinOf(domain.IdiomItem("de", "x"), "dict"))
	assert.Equal(t, "dict", service.pinOf(domain.WordItem("de", "x", "NOUN", ""), "dict"))
}

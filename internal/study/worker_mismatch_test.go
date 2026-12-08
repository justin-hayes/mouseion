package study

import (
	"errors"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const thirdText = "Am Abend sitzt die ganze Familie zusammen im warmen Haus."

func lemmaMismatch() enrichment.ContextualMeaning {
	return enrichment.ContextualMeaning{UnresolvedKind: enrichment.ContextualGlossUnresolvedLemmaMismatch, UnresolvedReason: "another word"}
}

// A lemma_mismatch answer moves preparation to the word's next sentence in the
// existing order, and records the rejected occurrence (issue #2723).
func TestWorkMovesToTheNextSentenceAfterALemmaMismatch(t *testing.T) {
	t.Parallel()
	first := occurrence(readingBook, goodText, 1)
	store := &fakeStore{
		tierBook:    readingBook,
		occurrences: []domain.ConcordanceResultOccurrence{first, occurrence(otherBook, otherText, 2)},
	}
	enricher := &fakeEnricher{answers: []enrichment.ContextualMeaning{lemmaMismatch()}, meaning: resolved()}
	require.NoError(t, work(newWorker(store, enricher)))

	require.Len(t, enricher.requests, 2)
	assert.Equal(t, goodText, enricher.requests[0].ExampleSentence, "the tier Book's sentence is asked first")
	assert.Equal(t, otherText, enricher.requests[1].ExampleSentence, "then the next sentence in the order")
	require.NotNil(t, store.ready)
	assert.Equal(t, otherBook, store.ready.BookID)
	assert.Equal(t, otherText, store.ready.Sentence)
	assert.Equal(t, []domain.StudyOccurrenceRef{first.StudyRef()}, store.mismatches, "the rejected occurrence is remembered")
	assert.Empty(t, store.unpreparable)
}

// A sentence the provider already rejected for the word is never sent again,
// whichever job asked (issue #2723).
func TestWorkNeverSendsARejectedSentenceAgain(t *testing.T) {
	t.Parallel()
	rejected := occurrence(otherBook, goodText, 1)
	store := &fakeStore{
		occurrences: []domain.ConcordanceResultOccurrence{rejected, occurrence(otherBook, otherText, 2)},
		mismatches:  []domain.StudyOccurrenceRef{rejected.StudyRef()},
	}
	enricher := &fakeEnricher{meaning: resolved()}
	require.NoError(t, work(newWorker(store, enricher)))

	require.Len(t, enricher.requests, 1)
	assert.Equal(t, otherText, enricher.requests[0].ExampleSentence)
	require.NotNil(t, store.ready)
	assert.Equal(t, otherText, store.ready.Sentence)
}

// A rejection is matched in the run it was made in, so a new analysis of the
// sentence is asked again.
func TestWorkAsksARejectedSentenceAgainInANewRun(t *testing.T) {
	t.Parallel()
	current := occurrence(otherBook, goodText, 1)
	stale := current.StudyRef()
	stale.AnalysisRunID = "run-replaced"
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{current}, mismatches: []domain.StudyOccurrenceRef{stale}}
	enricher := &fakeEnricher{meaning: resolved()}
	require.NoError(t, work(newWorker(store, enricher)))
	require.Len(t, enricher.requests, 1)
	require.NotNil(t, store.ready)
}

// When every sentence is rejected the word is unpreparable for its meaning, as
// a single rejection made it before, with the evidence it was tried on.
func TestWorkRecordsAMeaningOmissionWhenEverySentenceIsRejected(t *testing.T) {
	t.Parallel()
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{occurrence(otherBook, goodText, 1), occurrence(otherBook, otherText, 2)}}
	enricher := &fakeEnricher{meaning: lemmaMismatch()}
	require.NoError(t, work(newWorker(store, enricher)))

	assert.Len(t, enricher.requests, 2)
	assert.Len(t, store.mismatches, 2)
	assert.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)
	assert.Equal(t, domain.StudyEvidenceFingerprint(nil), store.evidence, "the occurrences the attempt saw are recorded with the omission")
	assert.Nil(t, store.ready)
}

// A word whose only passing sentence was rejected earlier keeps the meaning
// omission and asks the provider nothing.
func TestWorkRecordsAMeaningOmissionWithoutAskingWhenTheOnlySentenceWasRejected(t *testing.T) {
	t.Parallel()
	rejected := occurrence(otherBook, goodText, 1)
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{rejected}, mismatches: []domain.StudyOccurrenceRef{rejected.StudyRef()}}
	enricher := &fakeEnricher{meaning: resolved()}
	require.NoError(t, work(newWorker(store, enricher)))
	assert.Empty(t, enricher.requests)
	assert.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)
}

// One preparation makes at most maxMismatchAttempts provider calls. The
// rejections are kept, so the next attempt starts past them.
func TestWorkBoundsTheProviderCallsOfOnePreparation(t *testing.T) {
	t.Parallel()
	occurrences := []domain.ConcordanceResultOccurrence{
		occurrence(otherBook, goodText, 1), occurrence(otherBook, otherText, 2),
		occurrence(otherBook, thirdText, 3), occurrence(readingBook, goodText, 4),
	}
	store := &fakeStore{occurrences: occurrences}
	enricher := &fakeEnricher{meaning: lemmaMismatch()}
	require.NoError(t, work(newWorker(store, enricher)))
	assert.Len(t, enricher.requests, maxMismatchAttempts)
	assert.Len(t, store.mismatches, maxMismatchAttempts)
	assert.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)

	next := &fakeEnricher{meaning: resolved()}
	store.unpreparable = ""
	require.NoError(t, work(newWorker(store, next)))
	require.Len(t, next.requests, 1, "the next attempt asks only the sentence not yet rejected")
	require.NotNil(t, store.ready)
	assert.Equal(t, readingBook, store.ready.BookID)
}

// Every other unresolved answer keeps today's behaviour: the word is
// unpreparable after one sentence, and nothing is recorded as a mismatch.
func TestWorkStopsAtOtherUnresolvedAnswers(t *testing.T) {
	t.Parallel()
	for name, meaning := range map[string]enrichment.ContextualMeaning{
		"ambiguous":       {UnresolvedKind: enrichment.ContextualGlossUnresolvedAmbiguous},
		"no translation":  {Gloss: "a building"},
		"no kind at all":  {},
		"no gloss either": {SentenceTranslation: "The house."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{occurrence(otherBook, goodText, 1), occurrence(otherBook, otherText, 2)}}
			enricher := &fakeEnricher{meaning: meaning}
			require.NoError(t, work(newWorker(store, enricher)))
			assert.Len(t, enricher.requests, 1)
			assert.Empty(t, store.mismatches)
			assert.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)
		})
	}
}

// A refresh never looks past its pinned occurrence: a rejection is recorded
// and the refresh fails as before, and a pinned occurrence rejected earlier is
// not asked again.
func TestWorkRecordsARefreshsLemmaMismatchAndNeverAsksItAgain(t *testing.T) {
	t.Parallel()
	pinned := occurrence(otherBook, goodText, 1)
	store := &fakeStore{pinned: pinned, occurrences: []domain.ConcordanceResultOccurrence{pinned, occurrence(otherBook, otherText, 2)}}
	worker := refreshWorker(store)
	enricher := &fakeEnricher{meaning: lemmaMismatch()}
	worker.Enricher = enricher
	require.NoError(t, work(worker))
	assert.Len(t, enricher.requests, 1)
	assert.Equal(t, []domain.StudyOccurrenceRef{pinned.StudyRef()}, store.mismatches)
	assert.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)
	assert.Nil(t, store.ready)

	again := &fakeEnricher{meaning: resolved()}
	worker.Enricher = again
	store.unpreparable = ""
	require.NoError(t, work(worker))
	assert.Empty(t, again.requests, "the rejected pinned sentence is not sent again")
	assert.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)
}

func TestWorkReportsMismatchStoreErrors(t *testing.T) {
	t.Parallel()
	t.Run("reading", func(t *testing.T) {
		t.Parallel()
		store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{occurrence(otherBook, goodText, 1)}, listMismatchesErr: errors.New("mismatches unavailable")}
		enricher := &fakeEnricher{meaning: resolved()}
		require.EqualError(t, work(newWorker(store, enricher)), "mismatches unavailable")
		assert.Empty(t, enricher.requests)
	})
	t.Run("recording", func(t *testing.T) {
		t.Parallel()
		store := &fakeStore{
			occurrences:       []domain.ConcordanceResultOccurrence{occurrence(otherBook, goodText, 1), occurrence(otherBook, otherText, 2)},
			recordMismatchErr: errors.New("write unavailable"),
		}
		enricher := &fakeEnricher{meaning: lemmaMismatch()}
		require.EqualError(t, work(newWorker(store, enricher)), "write unavailable")
		assert.Len(t, enricher.requests, 1, "the job fails and River retries it")
		assert.Empty(t, store.unpreparable)
	})
}

package study

import (
	"errors"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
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

	t.Run("the tier Book's sentence is asked first, then the next", func(t *testing.T) {
		t.Parallel()
		require.Len(t, enricher.requests, 2)
		require.Equal(t, goodText, enricher.requests[0].ExampleSentence)
		require.Equal(t, otherText, enricher.requests[1].ExampleSentence)
	})
	t.Run("the word is prepared from the next sentence", func(t *testing.T) {
		t.Parallel()
		require.NotNil(t, store.ready)
		require.Equal(t, otherBook, store.ready.BookID)
		require.Equal(t, otherText, store.ready.Sentence)
		require.Empty(t, store.unpreparable)
	})
	t.Run("the rejected occurrence is remembered", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []domain.StudyOccurrenceRef{first.StudyRef()}, store.mismatches)
	})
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
	require.Equal(t, otherText, enricher.requests[0].ExampleSentence)
	require.NotNil(t, store.ready)
	require.Equal(t, otherText, store.ready.Sentence)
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

	t.Run("each sentence is asked once and remembered", func(t *testing.T) {
		t.Parallel()
		require.Len(t, enricher.requests, 2)
		require.Len(t, store.mismatches, 2)
	})
	t.Run("the word is unpreparable for its meaning with its evidence", func(t *testing.T) {
		t.Parallel()
		require.Nil(t, store.ready)
		require.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)
		require.Equal(t, domain.StudyEvidenceFingerprint(nil), store.evidence)
	})
}

// A word whose only passing sentence was rejected earlier keeps the meaning
// omission and asks the provider nothing.
func TestWorkRecordsAMeaningOmissionWithoutAskingWhenTheOnlySentenceWasRejected(t *testing.T) {
	t.Parallel()
	rejected := occurrence(otherBook, goodText, 1)
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{rejected}, mismatches: []domain.StudyOccurrenceRef{rejected.StudyRef()}}
	enricher := &fakeEnricher{meaning: resolved()}
	require.NoError(t, work(newWorker(store, enricher)))
	require.Empty(t, enricher.requests)
	require.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)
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
	require.Len(t, enricher.requests, maxMismatchAttempts)
	require.Len(t, store.mismatches, maxMismatchAttempts)
	require.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)

	// The next attempt asks only the sentence not yet rejected.
	next := &fakeEnricher{meaning: resolved()}
	store.unpreparable = ""
	require.NoError(t, work(newWorker(store, next)))
	require.Len(t, next.requests, 1)
	require.NotNil(t, store.ready)
	require.Equal(t, readingBook, store.ready.BookID)
}

// Every other unresolved answer keeps today's behaviour: the word is
// unpreparable after one sentence, and nothing is recorded as a mismatch.
func TestWorkStopsAtOtherUnresolvedAnswers(t *testing.T) {
	t.Parallel()
	for name, meaning := range map[string]enrichment.ContextualMeaning{
		"an ambiguous answer":             {UnresolvedKind: enrichment.ContextualGlossUnresolvedAmbiguous},
		"a Gloss without a translation":   {Gloss: "a building"},
		"an answer with nothing":          {},
		"a translation without any Gloss": {SentenceTranslation: "The house."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{occurrence(otherBook, goodText, 1), occurrence(otherBook, otherText, 2)}}
			enricher := &fakeEnricher{meaning: meaning}
			require.NoError(t, work(newWorker(store, enricher)))
			require.Len(t, enricher.requests, 1)
			require.Empty(t, store.mismatches)
			require.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)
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
	require.Len(t, enricher.requests, 1)
	require.Equal(t, []domain.StudyOccurrenceRef{pinned.StudyRef()}, store.mismatches)
	require.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)
	require.Nil(t, store.ready)

	// The rejected pinned sentence is not sent again.
	again := &fakeEnricher{meaning: resolved()}
	worker.Enricher = again
	store.unpreparable = ""
	require.NoError(t, work(worker))
	require.Empty(t, again.requests)
	require.Equal(t, domain.StudyOmissionMeaning, store.unpreparable)
}

func TestWorkReportsMismatchStoreErrors(t *testing.T) {
	t.Parallel()
	t.Run("a failed read asks the provider nothing", func(t *testing.T) {
		t.Parallel()
		store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{occurrence(otherBook, goodText, 1)}, listMismatchesErr: errors.New("mismatches unavailable")}
		enricher := &fakeEnricher{meaning: resolved()}
		require.EqualError(t, work(newWorker(store, enricher)), "mismatches unavailable")
		require.Empty(t, enricher.requests)
	})
	t.Run("a failed record fails the job for River to retry", func(t *testing.T) {
		t.Parallel()
		store := &fakeStore{
			occurrences:       []domain.ConcordanceResultOccurrence{occurrence(otherBook, goodText, 1), occurrence(otherBook, otherText, 2)},
			recordMismatchErr: errors.New("write unavailable"),
		}
		enricher := &fakeEnricher{meaning: lemmaMismatch()}
		require.EqualError(t, work(newWorker(store, enricher)), "write unavailable")
		require.Len(t, enricher.requests, 1)
		require.Empty(t, store.unpreparable)
	})
}

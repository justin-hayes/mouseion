package study

import (
	"context"
	"errors"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const primerBook = "book-primer"

// workPrimer runs the Primer lane's worker for the fake store's current
// material, the way a study_prepare_primer_material job does.
func workPrimer(w *MaterialWorker) error {
	return (&PrimerMaterialWorker{Material: w}).Work(context.Background(), &river.Job[PreparePrimerMaterialArgs]{
		Args: PreparePrimerMaterialArgs{OwnerID: "owner", MaterialID: "m1"},
	})
}

// A Primer word takes the soonest passing upcoming occurrence of its source
// Book, in reading order, not the Corpus's best sentence (ADR 0178 §6).
func TestPrimerWorkChoosesTheSoonestUpcomingSentenceInReadingOrder(t *testing.T) {
	t.Parallel()
	store := &fakeStore{
		primerSource: domain.StudyPrimerSource{BookID: primerBook, StartOffset: 100, StartSentence: 1},
		occurrences: []domain.ConcordanceResultOccurrence{
			occurrence(primerBook, otherText, 1),
			occurrence(primerBook, thirdText, 2),
		},
	}
	enricher := &fakeEnricher{meaning: resolved()}

	require.NoError(t, workPrimer(newWorker(store, enricher)))

	require.NotNil(t, store.ready)
	assert.Equal(t, otherText, store.ready.Sentence, "the sooner upcoming occurrence is chosen")
	require.Len(t, enricher.requests, 1)
	assert.Equal(t, otherText, enricher.requests[0].ExampleSentence)
	assert.Equal(t, []string{primerBook}, store.priorities, "the concordance is read with the Primer source Book first")
}

// A Primer word's sentence may be prepared from outside Read text: the lane is
// the one place the restriction is lifted (ADR 0178 §6). The ordinary lane
// still waits for the same sentence.
func TestPrimerWorkLiftsTheReadTextRestriction(t *testing.T) {
	t.Parallel()
	store := &fakeStore{
		readText:     []domain.StudyBookReadText{{BookID: primerBook}},
		primerSource: domain.StudyPrimerSource{BookID: primerBook, StartOffset: 100, StartSentence: 1},
		occurrences:  []domain.ConcordanceResultOccurrence{occurrence(primerBook, otherText, 2)},
	}
	enricher := &fakeEnricher{meaning: resolved()}

	require.NoError(t, workPrimer(newWorker(store, enricher)))

	require.NotNil(t, store.ready, "Primer material is prepared from unread upcoming text")
	assert.Equal(t, otherText, store.ready.Sentence)
	require.Len(t, enricher.requests, 1)
}

// A Primer word with no passing upcoming sentence is not primed: no outcome is
// marked and no provider is asked. It records the Primer source it was tried
// against, so the lane skips it until the reading moves (ADR 0178 §6).
func TestPrimerWorkMarksNothingWithoutAPassingUpcomingSentence(t *testing.T) {
	t.Parallel()
	source := domain.StudyPrimerSource{BookID: primerBook}
	store := &fakeStore{
		primerSource: source,
		occurrences:  []domain.ConcordanceResultOccurrence{occurrence(primerBook, "Haus.", 1)},
	}
	enricher := &fakeEnricher{meaning: resolved()}

	require.NoError(t, workPrimer(newWorker(store, enricher)))

	assert.Nil(t, store.ready)
	assert.Empty(t, store.unpreparable, "the word is not marked unpreparable")
	assert.Empty(t, store.evidence, "no occurrence evidence is recorded")
	assert.Equal(t, domain.StudyPrimerSourceFingerprint(source), store.readingEvidence,
		"the source it was tried against is recorded, so the lane skips it until the reading moves")
	assert.Empty(t, enricher.requests, "no provider is asked")
}

// A failed write of the source marker is returned so River retries the job.
func TestPrimerWorkReportsAFailedSourceMarkerWrite(t *testing.T) {
	t.Parallel()
	store := &fakeStore{
		primerSource:       domain.StudyPrimerSource{BookID: primerBook},
		occurrences:        []domain.ConcordanceResultOccurrence{occurrence(primerBook, "Haus.", 1)},
		readingEvidenceErr: errPrimerSource,
	}
	require.ErrorIs(t, workPrimer(newWorker(store, &fakeEnricher{})), errPrimerSource)
}

// A Primer word ignores occurrences before its upcoming text starts and in
// other Books, so only an upcoming occurrence can supply its sentence.
func TestPrimerWorkIgnoresTextBeforeTheReadingPosition(t *testing.T) {
	t.Parallel()
	store := &fakeStore{
		primerSource: domain.StudyPrimerSource{BookID: primerBook, StartOffset: 150, StartSentence: 2},
		occurrences:  []domain.ConcordanceResultOccurrence{occurrence(primerBook, otherText, 1)},
	}
	enricher := &fakeEnricher{meaning: resolved()}

	require.NoError(t, workPrimer(newWorker(store, enricher)))

	assert.Nil(t, store.ready, "an occurrence before the reading position is already read, not upcoming")
	assert.Empty(t, store.unpreparable)
	assert.Empty(t, enricher.requests)
}

// A lemma_mismatch moves a Primer word to its next upcoming occurrence, as the
// ordinary lane moves on (ADR 0169, ADR 0178 §6).
func TestPrimerWorkMovesPastALemmaMismatch(t *testing.T) {
	t.Parallel()
	first := occurrence(primerBook, otherText, 1)
	store := &fakeStore{
		primerSource: domain.StudyPrimerSource{BookID: primerBook},
		occurrences:  []domain.ConcordanceResultOccurrence{first, occurrence(primerBook, thirdText, 2)},
	}
	enricher := &fakeEnricher{answers: []enrichment.ContextualMeaning{lemmaMismatch()}, meaning: resolved()}

	require.NoError(t, workPrimer(newWorker(store, enricher)))

	require.NotNil(t, store.ready)
	assert.Equal(t, thirdText, store.ready.Sentence, "the next upcoming occurrence supplies the sentence")
	require.Len(t, enricher.requests, 2)
	assert.Equal(t, []domain.StudyOccurrenceRef{first.StudyRef()}, store.mismatches)
}

// A language with no Primer source Book prepares nothing and marks nothing.
func TestPrimerWorkDoesNothingWithoutASourceBook(t *testing.T) {
	t.Parallel()
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{occurrence(primerBook, otherText, 1)}}
	enricher := &fakeEnricher{meaning: resolved()}

	require.NoError(t, workPrimer(newWorker(store, enricher)))

	assert.Nil(t, store.ready)
	assert.Empty(t, store.unpreparable)
	assert.Empty(t, store.priorities)
	assert.Empty(t, enricher.requests)
}

// A source read failure is returned so River retries the job.
func TestPrimerWorkReportsASourceReadFailure(t *testing.T) {
	t.Parallel()
	store := &fakeStore{primerSourceErr: errPrimerSource}
	require.ErrorIs(t, workPrimer(newWorker(store, &fakeEnricher{})), errPrimerSource)
}

// A worker with no dependencies reports a configuration failure rather than
// panicking.
func TestMaterialWorkersRequireConfiguration(t *testing.T) {
	t.Parallel()
	require.Error(t, (&MaterialWorker{}).Work(context.Background(), nil))
	require.Error(t, (&PrimerMaterialWorker{}).Work(context.Background(), nil))
}

var errPrimerSource = errors.New("primer source unavailable")

package study

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// A met sentence the quality gate rejects is no candidate: the word is
// introduced from a passing sentence it was not met in (spec #3261, #3270,
// #3271).
func TestWorkSkipsAMetSentenceThatFailsTheGate(t *testing.T) {
	t.Parallel()
	rejected := occurrence(readingBook, "Haus.", 1)
	rejected.LastMet = time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)
	passing := occurrence(otherBook, goodText, 2)
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{rejected, passing}}

	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))
	require.NotNil(t, store.ready)
	require.Equal(t, otherBook, store.ready.BookID, "the gate-failing met sentence is passed over")
	require.Equal(t, goodText, store.ready.Sentence)
}

// Among the sentences the learner met while reading, the one whose latest
// Encounter is later introduces the word, though its sentence ranks lower
// (spec #3261, #3270).
func TestWorkChoosesTheLatestMetSentenceAmongMetSentences(t *testing.T) {
	t.Parallel()
	earlier := occurrence(readingBook, goodText, 1)
	earlier.LastMet = time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)
	later := occurrence(otherBook, otherText, 2)
	later.LastMet = time.Date(2026, 11, 25, 4, 0, 0, 0, time.UTC)
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{earlier, later}}

	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))
	require.NotNil(t, store.ready)
	require.Equal(t, otherBook, store.ready.BookID, "the later Encounter wins")
	require.Equal(t, otherText, store.ready.Sentence)
}

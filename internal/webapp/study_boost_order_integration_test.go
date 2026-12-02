//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Active Boosts come first among new words, interleaved round-robin from the
// most recent, each in rank order; the rest follows by frequency across the To
// Read Books (ADR 0141 §3).
func TestNewWordBatchesTakeBoostedWordsInTurnThenTheExistingOrder(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	boostWords := func(prefix string) []testutil.CorpusWord {
		var words []testutil.CorpusWord
		for i := 1; i <= 6; i++ {
			words = append(words, testutil.CorpusWord{Lemma: fmt.Sprintf("%s%d", prefix, i), UPOS: "NOUN", Occurrences: 7 - i})
		}
		return words
	}
	// 22 library words that occur far more often than any Boosted word.
	var library []testutil.CorpusWord
	for i := range 22 {
		library = append(library, testutil.CorpusWord{Lemma: fmt.Sprintf("lib%02d", i), UPOS: "NOUN", Occurrences: 100})
	}
	older := s.seedBook("older", boostWords("alpha")...)
	newer := s.seedBook("newer", boostWords("beta")...)
	s.seedBook("library", library...)
	now := time.Now()
	_, err := s.store.StartStudyBoost(s.ctx, s.owner.ID, older.ID, "", now)
	require.NoError(t, err)
	_, err = s.store.StartStudyBoost(s.ctx, s.owner.ID, newer.ID, "", now.Add(time.Minute))
	require.NoError(t, err)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })
	s.clock.Set(berlinTime(t, 25, 9, 0))

	s.page()
	s.take()
	// The batch is ten words: the five highest-ranked of each Boost, taken in
	// turn, before any library word.
	want := []string{"alpha1", "alpha2", "alpha3", "alpha4", "alpha5", "beta1", "beta2", "beta3", "beta4", "beta5"}
	assert.Equal(t, want, s.introducedLemmas())
	s.gradeAll()

	// The Boosts' last words follow, then the existing order.
	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.gradeAll()
	s.page()
	s.take()
	got := s.introducedLemmas()
	assert.Subset(t, got, []string{"alpha6", "beta6"}, "the Boosts' remaining words come next")
	var libraryTaken []string
	for _, lemma := range got {
		if len(lemma) == 5 && lemma[:3] == "lib" {
			libraryTaken = append(libraryTaken, lemma)
		}
	}
	slices.Sort(libraryTaken)
	assert.Equal(t, []string{"lib00", "lib01", "lib02", "lib03", "lib04", "lib05", "lib06", "lib07"}, libraryTaken, "then the library words by frequency and key")
}

// A Boosted word still being prepared is passed over: the batch takes the next
// ready words, and Today counts it as being prepared like any other word.
func TestNewWordBatchFallsBackWhileABoostedWordIsBeingPrepared(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	var boosted, library []testutil.CorpusWord
	for i := 1; i <= 10; i++ {
		boosted = append(boosted, testutil.CorpusWord{Lemma: fmt.Sprintf("alpha%02d", i), UPOS: "NOUN", Occurrences: 20 - i})
	}
	for i := range 12 {
		library = append(library, testutil.CorpusWord{Lemma: fmt.Sprintf("lib%02d", i), UPOS: "NOUN", Occurrences: 100})
	}
	book := s.seedBook("boosted", boosted...)
	s.seedBook("library", library...)
	s.provider.failures["alpha01"] = 1 << 20 // its material never becomes ready
	_, err := s.store.StartStudyBoost(s.ctx, s.owner.ID, book.ID, "", time.Now())
	require.NoError(t, err)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, 60*time.Second, "the other words to be ready", func() (bool, string) {
		return s.counts().Ready >= 21, "material still preparing"
	})
	s.clock.Set(berlinTime(t, 25, 9, 0))

	assert.Equal(t, 1, s.counts().Preparing, "the Boosted word counts as being prepared")
	assert.Contains(t, s.page(), `id="study-preparing"`)
	s.take()
	want := []string{"alpha02", "alpha03", "alpha04", "alpha05", "alpha06", "alpha07", "alpha08", "alpha09", "alpha10", "lib00"}
	assert.Equal(t, want, s.introducedLemmas(), "the batch takes the ready Boosted words, then the existing order")
}

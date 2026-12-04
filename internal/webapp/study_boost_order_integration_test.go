//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An active Boost gives its words no lead: new words are taken in tier order
// alone, here today's frequency order across the library (spec #3274).
func TestNewWordBatchesIgnoreAnActiveBoostsOrder(t *testing.T) {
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

	boostedMaterial := func() []domain.StudyMaterial {
		all, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
		require.NoError(t, err)
		var kept []domain.StudyMaterial
		for _, item := range all {
			if strings.HasPrefix(item.CanonicalLemma, "alpha") || strings.HasPrefix(item.CanonicalLemma, "beta") {
				kept = append(kept, item)
			}
		}
		return kept
	}
	materialBefore := boostedMaterial()
	require.NotEmpty(t, materialBefore, "the Boosted words' material is ready")

	// The first two batches are the most frequent library words: not one
	// Boosted word, ranked first by its Boost, is taken before them.
	assert.Equal(t, []string{"lib00", "lib01", "lib02", "lib03", "lib04", "lib05", "lib06", "lib07", "lib08", "lib09"}, s.nextBatch(t))
	s.page()
	s.take()
	assert.Equal(t, materialBefore, boostedMaterial(), "taking a batch leaves a Boosted word's ready Study material unchanged")
	for _, item := range s.progress() {
		assert.False(t, strings.HasPrefix(item.CanonicalLemma, "alpha") || strings.HasPrefix(item.CanonicalLemma, "beta"),
			"a Boosted word gains no Study progress before its turn")
	}
	s.gradeAll()

	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.gradeAll()
	assert.Equal(t, []string{"lib10", "lib11", "lib12", "lib13", "lib14", "lib15", "lib16", "lib17", "lib18", "lib19"}, s.nextBatch(t))
	s.page()
	s.take()
	s.gradeAll()

	// Only when the library's words run out does the frequency order reach the
	// Boosted ones, interleaved by frequency and key rather than by Boost.
	s.clock.Set(berlinTime(t, 27, 9, 0))
	s.gradeAll()
	assert.Equal(t, []string{"lib20", "lib21", "alpha1", "beta1", "alpha2", "beta2", "alpha3", "beta3", "alpha4", "beta4"}, s.nextBatch(t))
}

// A tier word still being prepared is passed over: the batch takes the next
// ready words, and Today counts it as being prepared like any other word.
func TestNewWordBatchFallsBackWhileATierWordIsBeingPrepared(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	words := []testutil.CorpusWord{{Lemma: "alpha01", UPOS: "NOUN", Occurrences: 200}}
	for i := range 12 {
		words = append(words, testutil.CorpusWord{Lemma: fmt.Sprintf("lib%02d", i), UPOS: "NOUN", Occurrences: 100})
	}
	s.seedBook("library", words...)
	s.provider.failures["alpha01"] = 1 << 20 // its material never becomes ready

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, 60*time.Second, "the other words to be ready", func() (bool, string) {
		return s.counts().Ready >= 12, "material still preparing"
	})
	s.clock.Set(berlinTime(t, 25, 9, 0))

	assert.Equal(t, 1, s.counts().Preparing, "the word still being prepared counts as being prepared")
	assert.Contains(t, s.page(), `id="study-preparing"`)
	s.take()
	want := []string{"lib00", "lib01", "lib02", "lib03", "lib04", "lib05", "lib06", "lib07", "lib08", "lib09"}
	assert.Equal(t, want, s.introducedLemmas(), "the batch takes the ready words, skipping the one still being prepared")
}

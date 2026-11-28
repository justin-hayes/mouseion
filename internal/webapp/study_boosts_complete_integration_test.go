//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Boost completes on its own: once every item is in study it leaves Today and
// its Book's detail, with no stored completion and no learner action.
func TestStudyBoostCompletesThroughStudyAndLeavesToday(t *testing.T) {
	s := newStudyHarness(t)
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })

	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	page := s.page()
	assert.Contains(t, page, `id="study-boosts"`)
	assert.Contains(t, page, "0 of 2 in study")
	assert.Contains(t, s.bookPage(book), "0 of 2 in study")

	s.take()
	var lemmas []string
	for _, progress := range s.progress() {
		lemmas = append(lemmas, progress.CanonicalLemma)
	}
	require.ElementsMatch(t, []string{"haus", "buch"}, lemmas, "the Boost's words are in study")

	assert.NotContains(t, s.page(), `id="study-boosts"`, "a complete Boost leaves Today")
	assert.NotContains(t, s.bookPage(book), "of 2 in study", "and its Book's detail")
	assert.Empty(t, s.boosts(book))
}

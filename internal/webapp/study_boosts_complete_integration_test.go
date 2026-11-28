//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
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
	assert.Contains(t, page, "0 of 2")
	assert.Contains(t, s.bookPage(book), "0 of 2")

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

// An Idiom the stream can no longer offer because the language's Idiom switch
// went off counts as done, so the Boost can complete. It is derived: turning the
// switch on again makes the Idiom remaining and the Boost returns.
func TestStudyBoostCompletesWhileItsIdiomIsSwitchedOffAndReturnsWhenSwitchedOn(t *testing.T) {
	s, on := idiomTodayHarness(t)
	var book domain.Book
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT id::text, owner_id::text, title FROM books WHERE owner_id=$1 AND title='Study reading'`, s.owner.ID).Scan(&book.ID, &book.OwnerID, &book.Title))
	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	require.Equal(t, 3, s.boosts(book)[0].Total, "two words and the Idiom")

	on.Store(false)
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })
	s.take()
	require.Len(t, s.progress(), 2, "the words are in study; the Idiom is not offered")

	assert.NotContains(t, s.page(), `id="study-boosts"`, "the Idiom cannot be offered, so the Boost is complete")

	on.Store(true)
	page := s.page()
	assert.Contains(t, page, `id="study-boosts"`, "switched on again, the Idiom is remaining")
	assert.Contains(t, page, "2 of 3")
}

//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Boost completes on its own: once every item is in study it leaves the
// Book's active Boosts, with no stored completion and no learner action.
func TestStudyBoostCompletesThroughStudy(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })

	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	boosts := s.boosts(book)
	require.Len(t, boosts, 1)
	assert.Equal(t, domain.BoostProgress{ID: boosts[0].ID, Language: "de", BookID: book.ID, CreatedAt: boosts[0].CreatedAt, Done: 0, Total: 2}, boosts[0])

	s.take()
	var lemmas []string
	for _, progress := range s.progress() {
		lemmas = append(lemmas, progress.CanonicalLemma)
	}
	require.ElementsMatch(t, []string{"haus", "buch"}, lemmas, "the Boost's words are in study")

	assert.Empty(t, s.boosts(book), "a complete Boost leaves the Book")
}

// An Idiom the stream can no longer offer because the language's Idiom switch
// went off counts as done, so the Boost can complete. It is derived: turning the
// switch on again makes the Idiom remaining and the Boost returns.
func TestStudyBoostCompletesWhileItsIdiomIsSwitchedOffAndReturnsWhenSwitchedOn(t *testing.T) {
	t.Parallel()
	s, on := idiomTodayHarness(t)
	var book domain.Book
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT id::text, owner_id::text, title FROM books WHERE owner_id=$1 AND title='Study reading'`, s.owner.ID).Scan(&book.ID, &book.OwnerID, &book.Title))
	boostsOf := func() []domain.BoostProgress {
		t.Helper()
		boosts, err := s.store.ListStudyBoostsForBook(s.ctx, s.owner.ID, book.ID, func(string) bool { return on.Load() })
		require.NoError(t, err)
		return boosts
	}
	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	require.Equal(t, 3, boostsOf()[0].Total, "two words and the Idiom")

	on.Store(false)
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })
	s.take()
	require.Len(t, s.progress(), 2, "the words are in study; the Idiom is not offered")

	assert.Empty(t, boostsOf(), "the Idiom cannot be offered, so the Boost is complete")

	on.Store(true)
	boosts := boostsOf()
	require.Len(t, boosts, 1, "switched on again, the Idiom is remaining")
	assert.Equal(t, 2, boosts[0].Done)
	assert.Equal(t, 3, boosts[0].Total)
}

// An Idiom whose Book's confirmed decisions leave it no candidate is dropped,
// as a word is, once the Book's Idiom counts are rebuilt. Until then the counts
// are not ready and the Idiom is not counted dropped.
func TestStudyBoostDropsAnIdiomTheBooksDecisionsLeaveNoCandidateOf(t *testing.T) {
	t.Parallel()
	s, _ := idiomTodayHarness(t)
	var book domain.Book
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT id::text, owner_id::text, title FROM books WHERE owner_id=$1 AND title='Study reading'`, s.owner.ID).Scan(&book.ID, &book.OwnerID, &book.Title))
	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	require.Equal(t, 3, s.boosts(book)[0].Total, "two words and the Idiom")

	// Every occurrence of "haus" is excluded: the word is dropped at once; the
	// Idiom's counts wait for their rebuild.
	for sentence := range int64(3) {
		s.decide(book.ID, "haus", sentence, "exclude", "")
	}
	assert.Equal(t, 1, s.boosts(book)[0].Done, "the word is dropped; the Idiom's counts are not ready")

	s.buildIdiomCounts(book, newFakeIdiomLookup(germanIdiom("mit dem haus")))
	assert.Equal(t, 2, s.boosts(book)[0].Done, "the rebuilt counts hold no candidate of the Idiom")
}

// A discarded item is done, so discarding the last remaining word of a Boost
// completes it; restoring the word, while the Book is still on Reading, brings
// the Boost back with that word remaining.
func TestStudyBoostCountsADiscardedWordAsDoneUntilItIsRestored(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })

	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	s.take()
	require.Len(t, s.progress(), 2)
	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	require.Len(t, s.progress(), 1, "the discarded word is no longer in study")
	assert.Empty(t, s.boosts(book), "the other word is in study and the discarded one is done, so the Boost is complete")

	discards := s.discards()
	require.Len(t, discards, 1)
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards/"+discards[0].ID+"/restore", url.Values{"language": {"de"}}).Code)
	boosts := s.boosts(book)
	require.Len(t, boosts, 1, "a restored word reopens the Boost")
	assert.Equal(t, 1, boosts[0].Done)
	assert.Equal(t, 2, boosts[0].Total)
}

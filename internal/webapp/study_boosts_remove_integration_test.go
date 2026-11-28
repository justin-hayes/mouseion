//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Removing a Book from Reading ends its Boosts and leaves Study progress alone;
// another Book's Boosts stay.
func TestRemovingABookFromReadingEndsItsBoosts(t *testing.T) {
	s := newStudyHarness(t)
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	other := s.seedBook("other", testutil.CorpusWord{Lemma: "zug", UPOS: "NOUN", Occurrences: 1})
	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	_, status = s.boostBook(other)
	require.Equal(t, http.StatusSeeOther, status)
	require.Len(t, s.boosts(book), 1)
	before, err := s.store.ListStudyProgress(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)

	removed := s.post("/library/books/"+book.ID+"/remove", url.Values{})
	require.Equal(t, http.StatusSeeOther, removed.Code, removed.Body.String())

	assert.Empty(t, s.boosts(book), "the Book's Boosts ended")
	assert.Len(t, s.boosts(other), 1, "another Book's Boost stays")
	after, err := s.store.ListStudyProgress(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, before, after, "Study progress is unchanged")
}

//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Removing a Book from Reading ends its Boosts and leaves Study progress alone;
// another Book's Boosts stay, and adding the Book back does not revive them.
func TestRemovingABookFromReadingEndsItsBoosts(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.take() // words are in study before the Remove
	book := s.seedBook("boosted", testutil.CorpusWord{Lemma: "kuh", UPOS: "NOUN", Occurrences: 3}, testutil.CorpusWord{Lemma: "pferd", UPOS: "NOUN", Occurrences: 2})
	other := s.seedBook("other", testutil.CorpusWord{Lemma: "zug", UPOS: "NOUN", Occurrences: 1})
	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	_, status = s.boostBook(other)
	require.Equal(t, http.StatusSeeOther, status)
	require.Len(t, s.boosts(book), 1)
	before := s.progress()
	require.NotEmpty(t, before)

	removed := s.post("/library/books/"+book.ID+"/remove", url.Values{})
	require.Equal(t, http.StatusSeeOther, removed.Code, removed.Body.String())

	assert.Empty(t, s.boosts(book), "the Book's Boosts ended")
	assert.Len(t, s.boosts(other), 1, "another Book's Boost stays")
	assert.Equal(t, before, s.progress(), "Study progress is unchanged")

	require.NoError(t, s.store.SetBookDisposition(s.ctx, s.owner.ID, book.ID, domain.BookDispositionToRead))
	assert.Empty(t, s.boosts(book), "adding the Book back does not revive its Boosts")
}

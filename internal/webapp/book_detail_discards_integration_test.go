//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Book detail lists a Discarded word as Discarded, never In study, with a
// Restore labelled by the word that is the same operation as the Corpus page's
// (ADR 0146 §8).
func TestBookDetailShowsADiscardedWordWithRestore(t *testing.T) {
	s := newStudyHarness(t)
	s.prepared()
	s.post("/study/batches/take", url.Values{"language": {"de"}})
	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	discards := s.discards()
	require.Len(t, discards, 1)

	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	detail := bookDetailURL(books[0].ID)
	headword := lemmadisplay.Format("de", card.CanonicalLemma, card.UPOS)

	body := getAs(t, s.h, detail, s.cookies).Body.String()
	assert.Contains(t, body, `data-study-state>Discarded`)
	assert.Contains(t, body, `action="/study/discards/`+discards[0].ID+`/restore"`)
	assert.Contains(t, body, `aria-label="Restore `+headword+` (noun)"`)

	other := createAccount(t, s.ctx, s.store, "other-learner", "other-password")
	otherCookies, _ := loginCookies(t, s.h, other.Username, "other-password")
	assert.NotContains(t, getAs(t, s.h, detail, otherCookies).Body.String(), "/restore", "a discard belongs to its learner")

	// Another learner's or another language's restore is refused.
	path := "/study/discards/" + discards[0].ID + "/restore"
	assert.Equal(t, http.StatusNotFound, s.post(path, url.Values{"language": {"it"}, "return_to": {detail}}).Code)
	foreign := perform(t, s.h, http.MethodPost, path, url.Values{"language": {"de"}, "csrf_token": {otherCookies[0].Value}}, otherCookies)
	assert.Equal(t, http.StatusNotFound, foreign.Code)
	assert.Len(t, s.discards(), 1)

	restore := s.post(path, url.Values{"language": {"de"}, "return_to": {detail}})
	require.Equal(t, http.StatusSeeOther, restore.Code)
	assert.Equal(t, detail, restore.Header().Get("Location"), "Restore returns to the Book")
	assert.Empty(t, s.discards())
	after := getAs(t, s.h, detail, s.cookies).Body.String()
	assert.NotContains(t, after, "data-study-state>Discarded")
	assert.NotContains(t, after, "/restore")
}

//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Book detail's summary counts a Discarded word under Discarded and links it to
// Vocabulary; it no longer carries a Restore control (ADR 0208 §5). The restore
// endpoint still refuses a foreign or other-language request until #4392.
func TestBookDetailSummarisesADiscardedWordAndRestoreStillWorks(t *testing.T) {
	t.Parallel()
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

	body := getAs(t, s.h, detail, s.cookies).Body.String()
	assert.Contains(t, body, `<a href="/de/corpus/vocabulary?book=`+books[0].ID+`&amp;state=discarded">Discarded, 1 word</a>`)
	assert.NotContains(t, body, `action="/study/discards/`+discards[0].ID+`/restore"`)

	other := createAccount(t, s.ctx, s.store, "other-learner", "other-password")
	otherCookies, _ := loginCookies(t, s.h, other.Username, "other-password")

	// Another learner's or another language's restore is refused.
	path := "/study/discards/" + discards[0].ID + "/restore"
	assert.Equal(t, http.StatusNotFound, s.post(path, url.Values{"language": {"it"}, "return_to": {detail}}).Code)
	foreign := perform(t, s.h, http.MethodPost, path, url.Values{"language": {"de"}, "csrf_token": {otherCookies[0].Value}}, otherCookies)
	assert.Equal(t, http.StatusNotFound, foreign.Code)
	assert.Len(t, s.discards(), 1)

	restore := s.post(path, url.Values{"language": {"de"}, "return_to": {detail}})
	require.Equal(t, http.StatusSeeOther, restore.Code)
	assert.Equal(t, "/de/corpus/held#study-discards-heading", restore.Header().Get("Location"), "Restore from an old Book detail form opens the held page")
	assert.Empty(t, s.discards())
	after := getAs(t, s.h, detail, s.cookies).Body.String()
	assert.Contains(t, after, `<span>Discarded, 0 words</span>`)
	assert.NotContains(t, after, "state=discarded")
	assert.NotContains(t, after, "/restore")
}

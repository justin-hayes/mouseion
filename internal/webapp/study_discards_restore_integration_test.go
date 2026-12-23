//go:build integration

package webapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyRestoringADiscardedWordFromTheCorpusPageMakesItACandidateAgain(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()

	empty := getAs(t, s.h, "/de/corpus/held", s.cookies)
	require.Equal(t, http.StatusOK, empty.Code)
	assert.Contains(t, empty.Body.String(), "Nothing is discarded.")

	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	discards := s.discards()
	require.Len(t, discards, 1)

	headword := lemmadisplay.Format("de", card.CanonicalLemma, card.UPOS)
	page := getAs(t, s.h, "/de/corpus/held", s.cookies).Body.String()
	assert.Contains(t, page, `id="study-discards"`)
	assert.Contains(t, page, headword)
	assert.Contains(t, page, "(noun)")
	assert.Contains(t, page, `aria-label="Restore `+headword+` (noun)"`)
	assert.NotContains(t, page, "Nothing is discarded.")

	other := createAccount(t, s.ctx, s.store, "other-learner", "other-password")
	otherCookies, _ := loginCookies(t, s.h, other.Username, "other-password")
	assert.NotContains(t, getAs(t, s.h, "/de/corpus/held", otherCookies).Body.String(), `id="study-discard-`+discards[0].ID, "discards belong to their learner")

	restore := s.post("/study/discards/"+discards[0].ID+"/restore", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, restore.Code)
	assert.Equal(t, "/de/corpus/held#study-discards-heading", restore.Header().Get("Location"))
	assert.Empty(t, s.discards())
	assert.Contains(t, getAs(t, s.h, "/de/corpus/held", s.cookies).Body.String(), "Nothing is discarded.")

	// A second tap finds nothing to restore, and a fresh plan offers the
	// restored word as a new-word candidate again.
	assert.Equal(t, http.StatusNotFound, s.post("/study/discards/"+discards[0].ID+"/restore", url.Values{"language": {"de"}}).Code)
	s.clearTodayPlan()
	require.Contains(t, s.nextBatch(t), card.CanonicalLemma)
}

// Restore from a Vocabulary row validates its Vocabulary return address and
// the submitted page and revision before writing: stale, malformed or
// unavailable addresses restore nothing, while the valid address restores the
// word and returns to the same list.
func TestStudyRestoringDiscardedWordValidatesVocabularyReturnTo(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedBook("reading", testutil.CorpusWord{Lemma: "wort00", UPOS: "NOUN", Occurrences: 1})
	discardID := s.seedHeldRow("word", "wort00", "NOUN", "discarded", s.clock.Now())
	page := getAs(t, s.h, "/de/corpus/vocabulary?q=wort", s.cookies)
	require.Equal(t, http.StatusOK, page.Code, page.Body.String())
	rowHTML := renderedVocabularyRow(t, page.Body.String(), "wort00")
	action, fields := renderedFormFor(t, rowHTML, `action="/study/discards/`+discardID+`/restore"`)
	require.Equal(t, "/study/discards/"+discardID+"/restore", action)
	validReturnTo := fields.Get("return_to")

	postRestore := func(returnTo string) *httptest.ResponseRecorder {
		t.Helper()
		return s.post(action, url.Values{"language": {"de"}, "return_to": {returnTo}})
	}

	stale, err := url.Parse(validReturnTo)
	require.NoError(t, err)
	staleQuery := stale.Query()
	staleQuery.Set("rev", "stale-revision")
	stale.RawQuery = staleQuery.Encode()
	staleResponse := postRestore(stale.String())
	require.Equal(t, http.StatusConflict, staleResponse.Code, staleResponse.Body.String())
	assert.Contains(t, staleResponse.Body.String(), "This word list changed since the page was loaded. Nothing was changed.")
	require.Len(t, s.discards(), 1, "a stale Vocabulary restore changes nothing")

	malformed := postRestore("/de/corpus/vocabulary?book=%ZZ")
	require.Equal(t, http.StatusBadRequest, malformed.Code, malformed.Body.String())
	assert.Contains(t, malformed.Body.String(), "address is not valid. Nothing was changed.")
	require.Len(t, s.discards(), 1, "a malformed Vocabulary restore changes nothing")

	unavailable, err := url.Parse(validReturnTo)
	require.NoError(t, err)
	unavailableQuery := unavailable.Query()
	unavailableQuery.Set("book", "missing-book")
	unavailable.RawQuery = unavailableQuery.Encode()
	unavailableResponse := postRestore(unavailable.String())
	require.Equal(t, http.StatusNotFound, unavailableResponse.Code, unavailableResponse.Body.String())
	assert.Contains(t, unavailableResponse.Body.String(), "Those Books are not available. Nothing was changed.")
	require.Len(t, s.discards(), 1, "an unavailable Book in the Vocabulary restore changes nothing")

	restored := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, restored.Code, restored.Body.String())
	location, err := url.Parse(restored.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", location.Path)
	assert.Equal(t, validReturnTo, restored.Header().Get("Location"))
	assert.Empty(t, s.discards())
}

// An old Book detail Restore form still restores its word, then opens the
// held-items page's Discarded section instead of returning to Book detail
// (ADR 0208 §4, §5; ADR 0146 §8).
func TestRestoreFromBookDetailOpensHeldItems(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	discards := s.discards()
	require.Len(t, discards, 1)

	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)

	restore := s.post("/study/discards/"+discards[0].ID+"/restore", url.Values{
		"language": {"de"}, "return_to": {bookDetailURL(books[0].ID)},
	})
	require.Equal(t, http.StatusSeeOther, restore.Code, restore.Body.String())
	assert.Equal(t, "/de/corpus/held#study-discards-heading", restore.Header().Get("Location"))
	assert.Empty(t, s.discards(), "the word is restored")
	page := getAs(t, s.h, "/de/corpus/held", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "Nothing is discarded.")
}

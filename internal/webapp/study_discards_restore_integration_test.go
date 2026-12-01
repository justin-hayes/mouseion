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

func TestStudyRestoringADiscardedWordFromTheCorpusPageMakesItACandidateAgain(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()

	empty := getAs(t, s.h, "/de/corpus", s.cookies)
	require.Equal(t, http.StatusOK, empty.Code)
	assert.Contains(t, empty.Body.String(), "Nothing is discarded.")

	s.post("/study/batches/take", url.Values{"language": {"de"}})
	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	discards := s.discards()
	require.Len(t, discards, 1)

	headword := lemmadisplay.Format("de", card.CanonicalLemma, card.UPOS)
	page := getAs(t, s.h, "/de/corpus", s.cookies).Body.String()
	assert.Contains(t, page, `id="study-discards"`)
	assert.Contains(t, page, headword)
	assert.Contains(t, page, "(noun)")
	assert.Contains(t, page, `aria-label="Restore `+headword+` (noun)"`)
	assert.NotContains(t, page, "Nothing is discarded.")

	other := createAccount(t, s.ctx, s.store, "other-learner", "other-password")
	otherCookies, _ := loginCookies(t, s.h, other.Username, "other-password")
	assert.NotContains(t, getAs(t, s.h, "/de/corpus", otherCookies).Body.String(), `id="study-discard-`+discards[0].ID, "discards belong to their learner")

	restore := s.post("/study/discards/"+discards[0].ID+"/restore", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, restore.Code)
	assert.Equal(t, "/de/corpus", restore.Header().Get("Location"))
	assert.Empty(t, s.discards())
	assert.Contains(t, getAs(t, s.h, "/de/corpus", s.cookies).Body.String(), "Nothing is discarded.")

	// A second tap finds nothing to restore, and the restored word is
	// offered by a New-word batch again.
	assert.Equal(t, http.StatusNotFound, s.post("/study/discards/"+discards[0].ID+"/restore", url.Values{"language": {"de"}}).Code)
	s.post("/study/already-known", url.Values{"language": {"de"}, "progress": {s.currentCard().ID}, "reps": {"0"}})
	require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	introduced := false
	for _, word := range s.progress() {
		introduced = introduced || word.StudyItem == card.StudyItem
	}
	assert.True(t, introduced, "the restored word is a new-word candidate again")
}

func TestStudyRestoreIsRefusedForAForgedForeignOrUnknownRequest(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.post("/study/batches/take", url.Values{"language": {"de"}})
	card := s.currentCard()
	s.post("/study/discards", s.discardForm(card))
	discards := s.discards()
	require.Len(t, discards, 1)
	path := "/study/discards/" + discards[0].ID + "/restore"

	forged := perform(t, s.h, http.MethodPost, path, url.Values{"language": {"de"}, "csrf_token": {"forged"}}, s.cookies)
	assert.Equal(t, http.StatusForbidden, forged.Code)
	assert.Equal(t, http.StatusNotFound, s.post(path, url.Values{"language": {"it"}}).Code, "another language")
	assert.Equal(t, http.StatusNotFound, s.post("/study/discards/00000000-0000-4000-8000-000000000001/restore", url.Values{"language": {"de"}}).Code)
	assert.Equal(t, http.StatusNotFound, s.post("/study/discards/not-a-uuid/restore", url.Values{"language": {"de"}}).Code)

	other := createAccount(t, s.ctx, s.store, "other-learner", "other-password")
	otherCookies, _ := loginCookies(t, s.h, other.Username, "other-password")
	foreign := perform(t, s.h, http.MethodPost, path, url.Values{"language": {"de"}, "csrf_token": {otherCookies[0].Value}}, otherCookies)
	assert.Equal(t, http.StatusNotFound, foreign.Code, "another learner")
	assert.Len(t, s.discards(), 1, "nothing was restored")
}

func TestStudyCorpusPageSaysWhenTheDiscardedListCouldNotBeLoaded(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	_, err := s.store.Pool().Exec(s.ctx, `ALTER TABLE study_discard RENAME TO study_discard_unavailable`)
	require.NoError(t, err)

	page := getAs(t, s.h, "/de/corpus", s.cookies)
	require.Equal(t, http.StatusOK, page.Code, "the Corpus page stays usable")
	body := page.Body.String()
	assert.Contains(t, body, `id="study-discards-error"`)
	assert.Contains(t, body, "could not be loaded")
	assert.Contains(t, body, "Reload the page to try again")
	assert.NotContains(t, body, "Nothing is discarded.", "an unread list is not an empty one")
}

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

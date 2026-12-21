//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Corpus page lists the language's Marked known words newest first by
// disposition time, names each by headword and part of speech, and Unmark
// returns to the list with the Undo notice and form; Undo restores the mark.
// Another learner sees none of these marks (ADR 0206 §8, §9).
func TestStudyCorpusListsMarkedKnownWordsNewestFirstAndUndoesAnUnmark(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	back := "/de/corpus#study-known-marks-heading"
	empty := getAs(t, s.h, "/de/corpus", s.cookies).Body.String()
	assert.Contains(t, empty, `id="study-known-marks"`)
	assert.Contains(t, empty, `id="study-known-marks-heading">Marked known words</h2>`)
	assert.Contains(t, empty, "No Marked known words.")
	assert.Contains(t, empty, "Nothing is discarded.", "the Discarded list is unchanged")

	// MarkStudyWordsKnown stamps a new Marked known row at database time, so
	// the test places each mark at its own action time after marking it.
	mark := func(item domain.StudyItem, at time.Time) *url.URL {
		t.Helper()
		response := s.post("/study/known-marks", s.knownMarkForm(item, back))
		require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
		s.exec(`UPDATE study_discard SET disposition_at = $2 WHERE owner_id = $1 AND canonical_lemma = $3`, s.owner.ID, at, item.CanonicalLemma)
		location, err := url.Parse(response.Header().Get("Location"))
		require.NoError(t, err)
		return location
	}
	haus := domain.WordItem("de", "haus", "NOUN", "")
	buch := domain.WordItem("de", "buch", "NOUN", "")
	markedAt := s.clock.Now()
	mark(haus, markedAt)
	s.clock.Advance(time.Hour)
	secondMarkedAt := s.clock.Now()
	secondLocation := mark(buch, secondMarkedAt)
	assert.Equal(t, "/de/corpus", secondLocation.Path)
	assert.Equal(t, "study-known-marks-heading", secondLocation.Fragment)
	assert.Equal(t, "Marked Buch (noun) known everywhere in German.", secondLocation.Query().Get("message"))

	discards := s.discards()
	require.Len(t, discards, 2)
	ids := map[string]string{}
	for _, discard := range discards {
		assert.Equal(t, domain.StudyDiscardMarkedKnown, discard.Disposition)
		ids[discard.CanonicalLemma] = discard.ID
		if discard.CanonicalLemma == "haus" {
			assert.True(t, markedAt.Equal(discard.DispositionAt))
		}
		if discard.CanonicalLemma == "buch" {
			assert.True(t, secondMarkedAt.Equal(discard.DispositionAt))
		}
	}
	hausID, buchID := ids["haus"], ids["buch"]
	require.NotEmpty(t, hausID)
	require.NotEmpty(t, buchID)

	page := getAs(t, s.h, "/de/corpus", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	hausHeadword := lemmadisplay.Format("de", haus.CanonicalLemma, haus.UPOS)
	buchHeadword := lemmadisplay.Format("de", buch.CanonicalLemma, buch.UPOS)
	assert.Contains(t, body, `id="study-known-mark-`+hausID+`"`)
	assert.Contains(t, body, `id="study-known-mark-`+buchID+`"`)
	assert.Contains(t, body, `aria-label="Unmark `+hausHeadword+` (noun)"`)
	assert.Contains(t, body, `aria-label="Unmark `+buchHeadword+` (noun)"`)
	assert.Less(t, strings.Index(body, `id="study-known-mark-`+buchID+`"`), strings.Index(body, `id="study-known-mark-`+hausID+`"`),
		"the later mark is listed first")
	assert.NotContains(t, body, `id="study-discard-`, "Marked known words are not in the Discarded list")

	unmark := s.post("/study/known-marks/unmark", s.knownMarkForm(buch, back))
	require.Equal(t, http.StatusSeeOther, unmark.Code, unmark.Body.String())
	unmarkLocation, err := url.Parse(unmark.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus", unmarkLocation.Path)
	assert.Equal(t, "study-known-marks-heading", unmarkLocation.Fragment)
	assert.Equal(t, "Unmarked Buch (noun); Study can offer it again.", unmarkLocation.Query().Get("message"))
	batchID := unmarkLocation.Query().Get("known_batch")
	require.NotEmpty(t, batchID)

	afterUnmark := getAs(t, s.h, unmarkLocation.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, afterUnmark.Code)
	unmarkedBody := afterUnmark.Body.String()
	assert.Contains(t, unmarkedBody, "Unmarked Buch (noun); Study can offer it again.")
	assert.Contains(t, unmarkedBody, `id="study-known-mark-undo"`)
	assert.Contains(t, unmarkedBody, `action="/study/known-marks/batches/`+batchID+`/undo"`)
	assert.Contains(t, unmarkedBody, `name="back" value="/de/corpus#study-known-marks-heading"`)
	assert.Contains(t, unmarkedBody, `id="study-known-mark-`+hausID+`"`)
	assert.NotContains(t, unmarkedBody, `id="study-known-mark-`+buchID+`"`)

	other := createAccount(t, s.ctx, s.store, "other-learner", "other-password")
	otherCookies, _ := loginCookies(t, s.h, other.Username, "other-password")
	otherBody := getAs(t, s.h, "/de/corpus", otherCookies).Body.String()
	assert.NotContains(t, otherBody, `id="study-known-mark-`+hausID+`"`, "marks belong to their learner")
	assert.NotContains(t, otherBody, `id="study-known-mark-`+buchID+`"`)

	undo := s.post("/study/known-marks/batches/"+batchID+"/undo", url.Values{
		"language": {"de"}, "back": {back},
	})
	require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus", undoLocation.Path)
	assert.Equal(t, "study-known-marks-heading", undoLocation.Fragment)
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
	assert.Empty(t, undoLocation.Query().Get("known_batch"))
	restored := getAs(t, s.h, undoLocation.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, restored.Code)
	restoredBody := restored.Body.String()
	assert.Contains(t, restoredBody, "Undone.")
	assert.Contains(t, restoredBody, `id="study-known-mark-`+hausID+`"`)
	assert.Contains(t, restoredBody, `aria-label="Unmark `+buchHeadword+` (noun)"`, "Undo restores the unmarked word's row")
	assert.NotContains(t, restoredBody, `id="study-known-mark-undo"`)
	stored := s.discards()
	require.Len(t, stored, 2)
	for _, discard := range stored {
		assert.Equal(t, domain.StudyDiscardMarkedKnown, discard.Disposition)
	}

	// The undone batch names no Undo offer and no error when opened again.
	old := getAs(t, s.h, "/de/corpus?known_batch="+url.QueryEscape(batchID), s.cookies)
	require.Equal(t, http.StatusOK, old.Code)
	assert.NotContains(t, old.Body.String(), `id="study-known-mark-undo"`)
	assert.NotContains(t, old.Body.String(), "could not be loaded")
}

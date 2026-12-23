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
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// markKnownFromBook marks word known from the rendered row control of the
// learner's seeded Book list, returning the rendered form's action and fields.
func (s *studyHarness) markKnownFromBook(bookID string, word domain.StudyItem) *url.URL {
	s.t.Helper()
	action, fields := s.bookKnownMarkForm(bookID, word, "/study/known-marks")
	response := s.post(action, fields)
	require.Equal(s.t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(s.t, err)
	return location
}

// The held page lists the language's Marked known words newest first by
// disposition time, names each by headword and part of speech, and Unmark
// returns to the list with the Undo notice and form; Undo restores the mark.
// Another learner sees none of these marks (ADR 0206 §8, §9).
func TestStudyCorpusListsMarkedKnownWordsNewestFirstAndUndoesAnUnmark(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	bookID := books[0].ID
	back := "/de/corpus/held#study-known-marks-heading"
	empty := getAs(t, s.h, "/de/corpus/held", s.cookies).Body.String()
	assert.Contains(t, empty, `id="study-known-marks"`)
	assert.Contains(t, empty, `id="study-known-marks-heading">Marked known words</h2>`)
	assert.Contains(t, empty, "No Marked known words.")
	assert.Contains(t, empty, "Nothing is discarded.", "the Discarded list is unchanged")

	haus := domain.WordItem("de", "haus", "NOUN", "")
	buch := domain.WordItem("de", "buch", "NOUN", "")
	markedAt := s.clock.Now()
	firstLocation := s.markKnownFromBook(bookID, haus)
	assert.Equal(t, "/de/corpus/vocabulary", firstLocation.Path)
	assert.Equal(t, []string{bookID}, firstLocation.Query()["book"])
	assert.Equal(t, "Marked Haus (noun) known everywhere in German.", firstLocation.Query().Get("message"))
	// Separate transactions take the database's own disposition time; wait a
	// moment so the second mark is strictly newer.
	time.Sleep(2 * time.Millisecond)
	s.clock.Advance(time.Hour)
	secondMarkedAt := s.clock.Now()
	secondLocation := s.markKnownFromBook(bookID, buch)
	assert.Equal(t, "/de/corpus/vocabulary", secondLocation.Path)
	assert.Equal(t, []string{bookID}, secondLocation.Query()["book"])
	assert.Equal(t, "Marked Buch (noun) known everywhere in German.", secondLocation.Query().Get("message"))

	discards := s.discards()
	require.Len(t, discards, 2)
	byLemma := map[string]domain.StudyDiscard{}
	for _, discard := range discards {
		assert.Equal(t, domain.StudyDiscardMarkedKnown, discard.Disposition)
		byLemma[discard.CanonicalLemma] = discard
	}
	assert.True(t, markedAt.Equal(byLemma["haus"].DiscardedAt))
	assert.True(t, secondMarkedAt.Equal(byLemma["buch"].DiscardedAt))
	assert.True(t, byLemma["buch"].DispositionAt.After(byLemma["haus"].DispositionAt),
		"each mark takes the database time of its transition")
	hausID, buchID := byLemma["haus"].ID, byLemma["buch"].ID
	require.NotEmpty(t, hausID)
	require.NotEmpty(t, buchID)

	page := getAs(t, s.h, "/de/corpus/held", s.cookies)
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

	unmarkAction, unmarkFields := renderedFormFor(t, body, `name="word" value="`+browseRowKey(buch.UPOS, buch.CanonicalLemma, buch.LexicalDiscriminator)+`"`)
	assert.Equal(t, "/study/known-marks/unmark", unmarkAction)
	unmark := s.post(unmarkAction, unmarkFields)
	require.Equal(t, http.StatusSeeOther, unmark.Code, unmark.Body.String())
	unmarkLocation, err := url.Parse(unmark.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/held", unmarkLocation.Path)
	assert.Equal(t, "study-known-marks-heading", unmarkLocation.Fragment)
	assert.Equal(t, "Unmarked Buch (noun); Study can offer it again.", unmarkLocation.Query().Get("message"))
	batchID := unmarkLocation.Query().Get("known_batch")
	require.NotEmpty(t, batchID)

	afterUnmark := getAs(t, s.h, unmarkLocation.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, afterUnmark.Code)
	unmarkedBody := afterUnmark.Body.String()
	assert.Contains(t, unmarkedBody, "Unmarked Buch (noun); Study can offer it again.")
	undoAction, undoFields := renderedFormFor(t, unmarkedBody, `id="study-known-mark-undo"`)
	assert.Equal(t, "/study/known-marks/batches/"+batchID+"/undo", undoAction)
	assert.Equal(t, back, undoFields.Get("back"))
	assert.Contains(t, unmarkedBody, `id="study-known-mark-`+hausID+`"`)
	assert.NotContains(t, unmarkedBody, `id="study-known-mark-`+buchID+`"`)

	other := createAccount(t, s.ctx, s.store, "other-learner", "other-password")
	otherCookies, _ := loginCookies(t, s.h, other.Username, "other-password")
	otherBody := getAs(t, s.h, "/de/corpus/held", otherCookies).Body.String()
	assert.NotContains(t, otherBody, `id="study-known-mark-`+hausID+`"`, "marks belong to their learner")
	assert.NotContains(t, otherBody, `id="study-known-mark-`+buchID+`"`)

	undo := s.post(undoAction, undoFields)
	require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/held", undoLocation.Path)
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
		want := byLemma[discard.CanonicalLemma]
		assert.True(t, want.DiscardedAt.Equal(discard.DiscardedAt), "%s keeps its hold start", discard.CanonicalLemma)
		assert.True(t, want.DispositionAt.Equal(discard.DispositionAt), "%s keeps the mark's own disposition time", discard.CanonicalLemma)
	}

	// The undone batch names no Undo offer, no error and no stale receipt
	// notice when opened again.
	old := getAs(t, s.h, "/de/corpus/held?known_batch="+url.QueryEscape(batchID)+"&message="+url.QueryEscape("Unmarked Buch (noun); Study can offer it again."), s.cookies)
	require.Equal(t, http.StatusOK, old.Code)
	assert.NotContains(t, old.Body.String(), `id="study-known-mark-undo"`)
	assert.NotContains(t, old.Body.String(), "Unmarked Buch (noun); Study can offer it again.")
	assert.NotContains(t, old.Body.String(), "could not be loaded")
}

// The held page's bulk Unmark applies to the checked Marked known words in
// one batch, returns to the section with the count and Undo, and Undo restores
// every unmarked row (ADR 0206 §8, §9).
func TestStudyCorpusBulkUnmarkAndUndoRestoresTheBatch(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	bookID := books[0].ID
	words := []domain.StudyItem{
		domain.WordItem("de", "haus", "NOUN", ""),
		domain.WordItem("de", "buch", "NOUN", ""),
	}
	for _, word := range words {
		s.markKnownFromBook(bookID, word)
	}

	page := getAs(t, s.h, "/de/corpus/held", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	_, bulk := renderedFormFor(t, page.Body.String(), `id="study-known-mark-bulk"`)
	bulk.Del("word")
	for _, word := range words {
		bulk.Add("word", browseRowKey(word.UPOS, word.CanonicalLemma, word.LexicalDiscriminator))
	}
	response := s.post("/study/known-marks/unmark", bulk)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/held", location.Path)
	assert.Equal(t, "study-known-marks-heading", location.Fragment)
	assert.Equal(t, "Unmarked 2 words", location.Query().Get("message"))
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID)

	afterUnmark := getAs(t, s.h, location.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, afterUnmark.Code)
	body := afterUnmark.Body.String()
	assert.Contains(t, body, "Unmarked 2 words")
	assert.Contains(t, body, "No Marked known words.")
	undoAction, undoFields := renderedFormFor(t, body, `id="study-known-mark-undo"`)
	undo := s.post(undoAction, undoFields)
	require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/held", undoLocation.Path)
	assert.Equal(t, "study-known-marks-heading", undoLocation.Fragment)
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))

	restored := getAs(t, s.h, undoLocation.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, restored.Code)
	restoredBody := restored.Body.String()
	assert.Contains(t, restoredBody, "Undone.")
	assert.Equal(t, 2, strings.Count(restoredBody, `class="study-known-mark-entry"`), "Undo restores both marked rows")
	assert.NotContains(t, restoredBody, `id="study-known-mark-undo"`)
}

// The Study overview shows the Marked known words link with its count on a
// served language's row beside Details, and on an unserved language's row
// beside Discarded words; Study details carries the same link (ADR 0206 §9).
func TestStudyOverviewShowsMarkedKnownWordsLinkOnServedAndUnservedRows(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWithout(t, "it")
	s.prepared()
	s.seedBookIn("it", "italian", testutil.CorpusWord{Lemma: "casa", UPOS: "NOUN", Occurrences: 1})
	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	var germanBookID string
	for _, book := range books {
		if book.LanguageTag == "de" {
			germanBookID = book.ID
		}
	}
	require.NotEmpty(t, germanBookID)
	for _, word := range []domain.StudyItem{
		domain.WordItem("de", "haus", "NOUN", ""),
		domain.WordItem("de", "buch", "NOUN", ""),
	} {
		s.markKnownFromBook(germanBookID, word)
	}
	// An unserved language can still hold marks from before it became unserved.
	_, err = s.store.MarkStudyWordsKnown(s.ctx, s.owner.ID, "it", []domain.StudyItem{domain.WordItem("it", "casa", "NOUN", "")}, domain.StudyKnownMarkRow, s.clock.Now())
	require.NoError(t, err)

	overview := getAs(t, s.h, "/study", s.cookies)
	require.Equal(t, http.StatusOK, overview.Code)
	body := overview.Body.String()
	assert.Contains(t, body, `href="/de/corpus/held#study-known-marks-heading"`)
	assert.Contains(t, body, `aria-label="Marked known words in German, 2"`)
	assert.Contains(t, body, `Marked known words<span class="metadata">2</span>`)
	assert.Contains(t, body, `href="/de/study/details"`, "the served row keeps its Details link")
	assert.NotContains(t, body, `href="/de/corpus/held#study-discards-heading"`, "a served row leaves Discarded words to Details")
	assert.Contains(t, body, `href="/it/corpus/held#study-known-marks-heading"`)
	assert.Contains(t, body, `aria-label="Marked known words in Italian, 1"`)
	assert.Contains(t, body, `href="/it/corpus/held#study-discards-heading"`, "an unserved row keeps its Discarded words link")

	details := s.detailsPage("de")
	assert.Contains(t, details, `href="/de/corpus/held#study-known-marks-heading"`)
	assert.Contains(t, details, `aria-label="Marked known words in German, 2"`)
}

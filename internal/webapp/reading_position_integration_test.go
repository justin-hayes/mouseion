//go:build integration

package webapp

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *studyHarness) recordPosition(bookID, percent string, extra url.Values) *httptest.ResponseRecorder {
	s.t.Helper()
	form := url.Values{"csrf_token": {s.cookies[0].Value}, "return_to": {bookDetailURL(bookID)}, "percent": {percent}}
	maps.Copy(form, extra)
	return perform(s.t, s.h, http.MethodPost, readingPositionURL(bookID), form, s.cookies)
}

func TestBookDetailWithoutAPositionSaysSo(t *testing.T) {
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})

	page := getAs(t, s.h, bookDetailURL(bookID), s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Reading position")
	assert.Contains(t, body, "No position yet")
	assert.Contains(t, body, `<label for="reading-position-percent">Percentage read</label>`)
	assert.Contains(t, body, `inputmode="decimal"`)
}

func TestEnteringAPercentageShowsTheReadingPositionOnBookDetail(t *testing.T) {
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})

	response := s.recordPosition(bookID, "35.7", nil)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location := response.Header().Get("Location")
	assert.Contains(t, location, bookDetailURL(bookID)+"?message=")

	page := getAs(t, s.h, location, s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Reading position recorded.")
	assert.Contains(t, body, "<strong>35%</strong>", "the percentage is whole and rounded down")
	assert.Contains(t, body, `<time datetime="2026-11-25">November 25, 2026</time>`)
	assert.Contains(t, body, "entered by you")
	assert.NotContains(t, body, "No position yet")
}

func TestTheLatestEntryIsTheReadingPositionEvenWhenLower(t *testing.T) {
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	require.Equal(t, http.StatusSeeOther, s.recordPosition(bookID, "80", nil).Code)
	require.Equal(t, http.StatusSeeOther, s.recordPosition(bookID, "99.6", nil).Code)
	assert.Contains(t, getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String(), "<strong>99%</strong>", "99.6% never shows as 100%")
	require.Equal(t, http.StatusSeeOther, s.recordPosition(bookID, "20", nil).Code)
	assert.Contains(t, getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String(), "<strong>20%</strong>")
}

func TestARefusedPositionKeepsTheInput(t *testing.T) {
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	for input, want := range map[string]string{
		"":      "Enter a percentage",
		"abc":   "as a number",
		"12.34": "as a number",
		"101":   "must be from 0 to 100",
		"-1":    "must be from 0 to 100",
	} {
		response := s.recordPosition(bookID, input, nil)
		require.Equal(t, http.StatusSeeOther, response.Code, input)
		location := response.Header().Get("Location")
		parsed, err := url.Parse(location)
		require.NoError(t, err)
		assert.Equal(t, bookDetailURL(bookID), parsed.Path)
		assert.Equal(t, input, parsed.Query().Get("percent"), "the entered value rides the redirect")

		page := getAs(t, s.h, location, s.cookies)
		require.Equal(t, http.StatusOK, page.Code)
		assert.Contains(t, page.Body.String(), want)
		assert.Contains(t, page.Body.String(), "No position yet", "a refusal records nothing")
		if input != "" {
			assert.Contains(t, page.Body.String(), `value="`+input+`"`, "the form is refilled")
		}
	}
}

func TestPositionEntryRefusesForeignReturnTargetsAndMissingCSRF(t *testing.T) {
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})

	foreign := s.recordPosition(bookID, "10", url.Values{"return_to": {"https://example.test/"}})
	require.Equal(t, http.StatusSeeOther, foreign.Code)
	assert.NotContains(t, foreign.Header().Get("Location"), "example.test")
	assert.NotContains(t, foreign.Header().Get("Location"), bookDetailURL(bookID))

	noToken := perform(t, s.h, http.MethodPost, readingPositionURL(bookID), url.Values{"percent": {"10"}}, s.cookies)
	assert.Equal(t, http.StatusForbidden, noToken.Code)
}

func TestPositionEntryForABookNotInReadingIsNotFound(t *testing.T) {
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	require.Equal(t, http.StatusNotFound, s.recordPosition("00000000-0000-4000-8000-000000000000", "10", nil).Code)

	removed := perform(t, s.h, http.MethodPost, "/library/books/"+bookID+"/remove", url.Values{"csrf_token": {s.cookies[0].Value}}, s.cookies)
	require.Equal(t, http.StatusSeeOther, removed.Code)
	assert.Equal(t, http.StatusNotFound, s.recordPosition(bookID, "10", nil).Code)
}

func (s *studyHarness) withdrawPosition(bookID string) *httptest.ResponseRecorder {
	s.t.Helper()
	form := url.Values{"csrf_token": {s.cookies[0].Value}}
	return perform(s.t, s.h, http.MethodPost, withdrawReadingPositionURL(bookID), form, s.cookies)
}

func TestUndoLastEntryRestoresThePreviousPosition(t *testing.T) {
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	assert.NotContains(t, getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String(), "Undo last entry", "nothing to undo yet")

	require.Equal(t, http.StatusSeeOther, s.recordPosition(bookID, "40", nil).Code)
	require.Equal(t, http.StatusSeeOther, s.recordPosition(bookID, "70", nil).Code)
	body := getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String()
	assert.Contains(t, body, "<strong>70%</strong>")
	assert.Contains(t, body, "Undo last entry")

	response := s.withdrawPosition(bookID)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location := response.Header().Get("Location")
	assert.Contains(t, location, bookDetailURL(bookID)+"?message=")
	page := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, page, "Last entry undone.")
	assert.Contains(t, page, "<strong>40%</strong>")

	require.Equal(t, http.StatusSeeOther, s.withdrawPosition(bookID).Code)
	page = getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String()
	assert.Contains(t, page, "No position yet")
	assert.NotContains(t, page, "Undo last entry")
}

func TestUndoWithNoEntryIsRefusedWithAReason(t *testing.T) {
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	response := s.withdrawPosition(bookID)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	assert.Contains(t, location, bookDetailURL(bookID)+"?error=")
	assert.Contains(t, getAs(t, s.h, location, s.cookies).Body.String(), "There is no entry to undo.")
}

func TestUndoRefusesMissingCSRFAndABookNotInReading(t *testing.T) {
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	require.Equal(t, http.StatusSeeOther, s.recordPosition(bookID, "10", nil).Code)
	noToken := perform(t, s.h, http.MethodPost, withdrawReadingPositionURL(bookID), url.Values{}, s.cookies)
	assert.Equal(t, http.StatusForbidden, noToken.Code)
	assert.Contains(t, getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String(), "<strong>10%</strong>", "a refused undo deletes nothing")

	assert.Equal(t, http.StatusNotFound, s.withdrawPosition("00000000-0000-4000-8000-000000000000").Code)
	removed := perform(t, s.h, http.MethodPost, "/library/books/"+bookID+"/remove", url.Values{"csrf_token": {s.cookies[0].Value}}, s.cookies)
	require.Equal(t, http.StatusSeeOther, removed.Code)
	assert.Equal(t, http.StatusNotFound, s.withdrawPosition(bookID).Code)
}

// The refusal for a latest report that is not manual cannot be reached through
// a handler yet: manual is the only source. The store contract holds the rule
// for adapters, and no other source exists to exercise it.

func TestReadingListEntriesShowTheWholePercentWhenThereIsAPosition(t *testing.T) {
	s := newStudyHarness(t)
	positioned := s.seedBook("positioned", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	bare := s.seedBook("bare", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})

	before := getAs(t, s.h, "/de/reading", s.cookies).Body.String()
	require.Contains(t, before, positioned.ID)
	assert.NotContains(t, before, "data-reading-position", "no position shows nothing")
	assert.NotContains(t, before, "0% read")

	require.Equal(t, http.StatusSeeOther, s.recordPosition(positioned.ID, "35.7", nil).Code)
	body := getAs(t, s.h, "/de/reading", s.cookies).Body.String()
	assert.Equal(t, 1, strings.Count(body, "data-reading-position"), "only the Book with a position shows one")
	assert.Contains(t, body, `data-reading-position="35"`)
	assert.Contains(t, body, "<strong>35%</strong> read", "rounded down")
	assert.Contains(t, body, bare.ID)

	removed := perform(t, s.h, http.MethodPost, "/library/books/"+positioned.ID+"/remove", url.Values{"csrf_token": {s.cookies[0].Value}}, s.cookies)
	require.Equal(t, http.StatusSeeOther, removed.Code, removed.Body.String())
	assert.NotContains(t, getAs(t, s.h, "/de/reading", s.cookies).Body.String(), "data-reading-position")

	// Adding the Book back restores its membership; the store contract covers
	// the catalogue Add route, so this test restores the row directly.
	restored, err := s.store.Pool().Exec(s.ctx, `UPDATE book_membership SET state = 'active', removed_at = NULL WHERE owner_id = $1 AND book_id = $2`, s.owner.ID, positioned.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, restored.RowsAffected())
	assert.Contains(t, getAs(t, s.h, "/de/reading", s.cookies).Body.String(), `data-reading-position="35"`, "the position returns with the Book")

	// A Read entry shows it too.
	require.NoError(t, s.store.MarkBookPreviouslyRead(s.ctx, s.owner.ID, positioned.ID))
	read := getAs(t, s.h, "/de/reading?history=read", s.cookies).Body.String()
	assert.Contains(t, read, `data-reading-position="35"`)
}

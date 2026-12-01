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

// recordPage enters a page and page count, with an optional percentage.
func (s *studyHarness) recordPage(bookID, page, pageCount, percent string) *httptest.ResponseRecorder {
	s.t.Helper()
	return s.recordPosition(bookID, percent, url.Values{"page": {page}, "page_count": {pageCount}})
}

func TestBookDetailWithoutAPositionSaysSo(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})

	page := getAs(t, s.h, bookDetailURL(bookID), s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Reading position")
	assert.Contains(t, body, "No position yet")
	assert.Contains(t, body, `<label for="reading-position-percent">Percentage read</label>`)
	assert.Contains(t, body, `inputmode="decimal"`)
	assert.Contains(t, body, `<label for="reading-position-page">Page</label>`)
	assert.Contains(t, body, `<label for="reading-position-page-count">Page count</label>`)
	assert.Contains(t, body, `id="reading-position-page" name="page" type="text" inputmode="numeric"`)
	assert.Contains(t, body, `id="reading-position-page-count" name="page_count" type="text" inputmode="numeric"`)
	assert.Contains(t, body, `name="page_count" type="text" inputmode="numeric" autocomplete="off" value=""`, "no page count is offered before one was entered")
}

func TestEnteringAPercentageShowsTheReadingPositionOnBookDetail(t *testing.T) {
	t.Parallel()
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
	assert.Contains(t, body, "<strong>35%</strong>", "the percentage is whole and floored")
	assert.Contains(t, body, `<time datetime="2026-11-25">November 25, 2026</time>`)
	assert.Contains(t, body, "entered by you")
	assert.NotContains(t, body, "No position yet")
}

func TestTheLatestEntryIsTheReadingPositionEvenWhenLower(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	require.Equal(t, http.StatusSeeOther, s.recordPosition(bookID, "80", nil).Code)
	require.Equal(t, http.StatusSeeOther, s.recordPosition(bookID, "99.6", nil).Code)
	assert.Contains(t, getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String(), "<strong>99%</strong>", "99.6% never shows as 100%")
	require.Equal(t, http.StatusSeeOther, s.recordPosition(bookID, "20", nil).Code)
	assert.Contains(t, getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String(), "<strong>20%</strong>")
}

func TestARefusedPositionKeepsTheInput(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	for _, tc := range []struct{ name, input, want string }{
		{"empty", "", "Enter a page and the page count, or a percentage"},
		{"letters", "abc", "as a number"},
		{"two decimals", "12.34", "as a number"},
		{"over 100", "101", "must be from 0 to 100"},
		{"negative", "-1", "must be from 0 to 100"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := s.recordPosition(bookID, tc.input, nil)
			require.Equal(t, http.StatusSeeOther, response.Code)
			location := response.Header().Get("Location")
			parsed, err := url.Parse(location)
			require.NoError(t, err)
			assert.Equal(t, bookDetailURL(bookID), parsed.Path)
			assert.Equal(t, tc.input, parsed.Query().Get("percent"), "the entered value rides the redirect")

			page := getAs(t, s.h, location, s.cookies)
			require.Equal(t, http.StatusOK, page.Code)
			assert.Contains(t, page.Body.String(), tc.want)
			assert.Contains(t, page.Body.String(), "No position yet", "a refusal records nothing")
			if tc.input != "" {
				assert.Contains(t, page.Body.String(), `value="`+tc.input+`"`, "the form is refilled")
			}
		})
	}
}

func TestPositionEntryRefusesForeignReturnTargetsAndMissingCSRF(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	response := s.withdrawPosition(bookID)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	assert.Contains(t, location, bookDetailURL(bookID)+"?error=")
	assert.Contains(t, getAs(t, s.h, location, s.cookies).Body.String(), "There is no entry to undo.")
}

func TestUndoRefusesMissingCSRFAndABookNotInReading(t *testing.T) {
	t.Parallel()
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

func TestEnteringAPageShowsItsPageFormAndRemembersThePageCount(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})

	response := s.recordPage(bookID, "120", "340", "")
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	page := getAs(t, s.h, response.Header().Get("Location"), s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "<strong>35%</strong>")
	assert.Contains(t, body, "page 120 of 340")
	assert.Contains(t, body, "entered by you")
	assert.Contains(t, body, `name="page_count" type="text" inputmode="numeric" autocomplete="off" value="340"`, "the page count is prefilled")
	assert.Contains(t, body, `name="page" type="text" inputmode="numeric" autocomplete="off" value=""`, "the page is not")
}

func TestThePageWinsWhenAPageAndAPercentageAreBothGiven(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	require.Equal(t, http.StatusSeeOther, s.recordPage(bookID, "50", "200", "90").Code)
	body := getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String()
	assert.Contains(t, body, "<strong>25%</strong>")
	assert.Contains(t, body, "page 50 of 200")
}

func TestThePageCountComesFromTheLatestEntryThatHadOne(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	require.Equal(t, http.StatusSeeOther, s.recordPage(bookID, "10", "300", "").Code)
	require.Equal(t, http.StatusSeeOther, s.recordPosition(bookID, "60", nil).Code)

	body := getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String()
	assert.Contains(t, body, "<strong>60%</strong>")
	assert.NotContains(t, body, "page 10 of 300", "the latest entry was by percentage")
	assert.Contains(t, body, `name="page_count" type="text" inputmode="numeric" autocomplete="off" value="300"`, "an older entry's count is still offered")

	require.Equal(t, http.StatusSeeOther, s.recordPage(bookID, "70", "350", "").Code)
	assert.Contains(t, getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String(), `name="page_count" type="text" inputmode="numeric" autocomplete="off" value="350"`, "the learner can change it")
}

func TestARefusedPageEntryKeepsTheInput(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	for _, tc := range []struct{ name, page, count, percent, want string }{
		{"page over count", "341", "340", "", "page must be from 0 to the page count"},
		{"negative page", "-1", "340", "", "page must be from 0 to the page count"},
		{"fractional page", "1.5", "340", "", "page as a whole number"},
		{"letters for page", "abc", "340", "", "page as a whole number"},
		{"missing count", "10", "", "", "page count as a whole number"},
		{"letters for count", "10", "x", "", "page count as a whole number"},
		{"zero count", "0", "0", "", "page count must be at least 1"},
		{"negative count", "5", "-3", "", "page count must be at least 1"},
		{"page over count with percent", "500", "340", "10", "page must be from 0 to the page count"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := s.recordPage(bookID, tc.page, tc.count, tc.percent)
			require.Equal(t, http.StatusSeeOther, response.Code)
			location := response.Header().Get("Location")
			parsed, err := url.Parse(location)
			require.NoError(t, err)
			assert.Equal(t, bookDetailURL(bookID), parsed.Path)
			assert.Equal(t, tc.page, parsed.Query().Get("position_page"))
			assert.Equal(t, tc.count, parsed.Query().Get("position_page_count"))

			body := getAs(t, s.h, location, s.cookies).Body.String()
			assert.Contains(t, body, tc.want)
			assert.Contains(t, body, "No position yet", "a refusal records nothing")
			assert.Contains(t, body, `name="page" type="text" inputmode="numeric" autocomplete="off" value="`+tc.page+`"`, "the page is refilled")
			assert.Contains(t, body, `name="page_count" type="text" inputmode="numeric" autocomplete="off" value="`+tc.count+`"`, "the page count is refilled")
		})
	}
}

func TestARefusedPageEntryDoesNotBreakTheWordListPage(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	response := s.recordPage(bookID, "9", "5", "")
	page := getAs(t, s.h, response.Header().Get("Location"), s.cookies)
	assert.Equal(t, http.StatusOK, page.Code, "the refusal's page value is not read as a word-list page")
}

func TestARefusedPageEntryKeepsTheRememberedCountOutOfTheWay(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	require.Equal(t, http.StatusSeeOther, s.recordPage(bookID, "10", "300", "").Code)
	response := s.recordPage(bookID, "9", "", "")
	body := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	assert.Contains(t, body, `name="page_count" type="text" inputmode="numeric" autocomplete="off" value=""`, "the learner's blank count is refilled, not replaced")
}

func TestReadingListEntriesShowTheWholePercentWhenThereIsAPosition(t *testing.T) {
	t.Parallel()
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
	assert.Contains(t, body, "<strong>35%</strong> read", "floored")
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

func (s *studyHarness) recordFromReading(bookID string, form url.Values) *httptest.ResponseRecorder {
	s.t.Helper()
	form.Set("csrf_token", s.cookies[0].Value)
	return perform(s.t, s.h, http.MethodPost, readingPositionURL(bookID), form, s.cookies)
}

func TestTheCurrentReadingTakesAPositionFromReadingAndReturnsThere(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	_, err := s.store.StartCurrentReading(s.ctx, s.owner.ID, "de", bookID)
	require.NoError(t, err)
	before, err := s.store.GetBookDetail(s.ctx, s.owner.ID, bookID)
	require.NoError(t, err)

	reading := getAs(t, s.h, "/de/reading", s.cookies)
	require.Equal(t, http.StatusOK, reading.Code)
	assert.Contains(t, reading.Body.String(), "No position yet")
	assert.Contains(t, reading.Body.String(), `action="`+readingPositionURL(bookID)+`"`)

	response := s.recordFromReading(bookID, url.Values{"page": {"120"}, "page_count": {"340"}})
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location := response.Header().Get("Location")
	parsed, err := url.Parse(location)
	require.NoError(t, err)
	assert.Equal(t, "/de/reading", parsed.Path)
	assert.Equal(t, "Reading position recorded.", parsed.Query().Get("message"))

	page := getAs(t, s.h, location, s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Reading position recorded.")
	assert.Contains(t, body, "<strong>35%</strong>")
	assert.Contains(t, body, "page 120 of 340")
	assert.Contains(t, body, "entered by you")
	assert.NotContains(t, body, "No position yet")
	assert.Contains(t, body, `name="page_count" type="text" inputmode="numeric" autocomplete="off" value="340"`, "the remembered count is prefilled")

	after, err := s.store.GetBookDetail(s.ctx, s.owner.ID, bookID)
	require.NoError(t, err)
	assert.Equal(t, before.Disposition, after.Disposition)
	current, err := s.store.GetCurrentReading(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.True(t, current.IsActive())
	assert.Equal(t, bookID, current.BookID)
}

func TestARefusedEntryOnTheCurrentReadingReturnsToReadingWithTheInput(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	_, err := s.store.StartCurrentReading(s.ctx, s.owner.ID, "de", bookID)
	require.NoError(t, err)

	response := s.recordFromReading(bookID, url.Values{"page": {"400"}, "page_count": {"340"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	parsed, err := url.Parse(location)
	require.NoError(t, err)
	assert.Equal(t, "/de/reading", parsed.Path)
	assert.Contains(t, parsed.Query().Get("error"), "The page must be from 0 to the page count")

	page := getAs(t, s.h, location, s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "The page must be from 0 to the page count")
	assert.Contains(t, body, `id="current-reading-position-page" name="page" type="text" inputmode="numeric" autocomplete="off" value="400"`)
	assert.Contains(t, body, `name="page_count" type="text" inputmode="numeric" autocomplete="off" value="340"`)
	assert.Contains(t, body, "No position yet", "a refusal records nothing")
}

// secondLearner signs another learner in and returns their cookies.
func (s *studyHarness) secondLearner() []*http.Cookie {
	s.t.Helper()
	createAccount(s.t, s.ctx, s.store, "other-learner", "other-password")
	cookies, _ := loginCookies(s.t, s.h, "other-learner", "other-password")
	return cookies
}

func TestAnotherLearnersBookIsRefusedAsNotFoundForRecordAndUndo(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	require.Equal(t, http.StatusSeeOther, s.recordPosition(bookID, "40", nil).Code)
	other := s.secondLearner()

	t.Run("record", func(t *testing.T) {
		form := url.Values{"csrf_token": {other[0].Value}, "percent": {"90"}}
		assert.Equal(t, http.StatusNotFound, perform(t, s.h, http.MethodPost, readingPositionURL(bookID), form, other).Code)
	})
	t.Run("undo", func(t *testing.T) {
		form := url.Values{"csrf_token": {other[0].Value}}
		assert.Equal(t, http.StatusNotFound, perform(t, s.h, http.MethodPost, withdrawReadingPositionURL(bookID), form, other).Code)
	})
	t.Run("the owner's position is unchanged", func(t *testing.T) {
		assert.Contains(t, getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String(), "<strong>40%</strong>")
	})
}

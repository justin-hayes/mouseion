//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookDetailOffersNoPositionForm(t *testing.T) {
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})

	body := getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String()
	assert.Contains(t, body, "No position yet")
	assert.NotContains(t, body, "Percentage read")
	assert.NotContains(t, body, "Page count")
	assert.NotContains(t, body, `action="/library/books/`+bookID+`/position"`)
	assert.NotContains(t, body, "Record Reading position")
}

func TestThePositionRecordRouteIsGone(t *testing.T) {
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})

	form := url.Values{"csrf_token": {s.cookies[0].Value}, "percent": {"10"}}
	response := perform(t, s.h, http.MethodPost, "/library/books/"+bookID+"/position", form, s.cookies)
	assert.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, response.Code)
	assert.Contains(t, getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String(), "No position yet", "the request records nothing")
}

func TestReadingListEntriesShowTheWholePercentWhenThereIsADevicePosition(t *testing.T) {
	s := newChapterSetup(t)

	before := s.readingPage(t, s.aliceCookies)
	assert.NotContains(t, before, "data-reading-position", "no position shows nothing")
	assert.NotContains(t, before, "0% read")

	s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[1]/body/p[1]")
	body := s.readingPage(t, s.aliceCookies)
	assert.Equal(t, 1, strings.Count(body, "data-reading-position"), "only the Book with a position shows one")
	assert.Contains(t, body, `data-reading-position="43"`)
	assert.Contains(t, body, "<strong>43%</strong> read")

	removed := perform(t, s.h, http.MethodPost, "/library/books/"+s.aliceBook.ID+"/remove", url.Values{"csrf_token": {s.aliceCSRF}}, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, removed.Code, removed.Body.String())
	assert.NotContains(t, s.readingPage(t, s.aliceCookies), "data-reading-position")

	// Adding the Book back restores its membership; the store contract covers
	// the catalogue Add route, so this test restores the row directly.
	restored, err := s.store.Pool().Exec(t.Context(), `UPDATE book_membership SET state = 'active', removed_at = NULL WHERE owner_id = $1 AND book_id = $2`, s.alice.ID, s.aliceBook.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, restored.RowsAffected())
	assert.Contains(t, s.readingPage(t, s.aliceCookies), `data-reading-position="43"`, "the position returns with the Book")

	// A Read entry shows it too.
	require.NoError(t, s.store.MarkBookPreviouslyRead(t.Context(), s.alice.ID, s.aliceBook.ID))
	read := getAs(t, s.h, "/de/reading?history=read", s.aliceCookies).Body.String()
	assert.Contains(t, read, `data-reading-position="43"`)
}

func TestAManualReportLeavesTheLatestDeviceReportShowing(t *testing.T) {
	s := newChapterSetup(t)
	s.startReading(t, s.alice, s.aliceBook)
	s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[1]/body/p[1]")

	_, err := s.store.Pool().Exec(t.Context(), `
		INSERT INTO reading_position_reports(owner_id, book_id, source, fraction, page, page_count, recorded_at)
		VALUES ($1, $2, 'manual', 0.9, 120, 340, now() + interval '1 hour')`, s.alice.ID, s.aliceBook.ID)
	require.NoError(t, err)

	up, err := migrations.FS.ReadFile("000114_delete_manual_position_reports.up.sql")
	require.NoError(t, err)
	_, err = s.store.Pool().Exec(t.Context(), string(up))
	require.NoError(t, err)

	detail := s.alicePage(t)
	assert.Contains(t, detail, `data-reading-position="43"`, "the latest remaining Device report is the position")
	assert.Contains(t, detail, "from Palma")
	assert.NotContains(t, detail, "90%", "the deleted manual report is not shown")
	assert.NotContains(t, detail, "page 120 of 340")

	hero := s.readingPage(t, s.aliceCookies)
	assert.Contains(t, hero, `data-reading-position="43"`)
	assert.NotContains(t, hero, "90%")
}

func TestTheCurrentReadingShowsItsDevicePositionWithoutAForm(t *testing.T) {
	s := newChapterSetup(t)
	s.startReading(t, s.alice, s.aliceBook)

	reading := s.readingPage(t, s.aliceCookies)
	assert.Contains(t, reading, "No position yet")

	s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[1]/body/p[1]")
	page := s.readingPage(t, s.aliceCookies)
	assert.Contains(t, page, "<strong>43%</strong>")
	assert.Contains(t, page, "from Palma")
	assert.NotContains(t, page, "No position yet")
	assert.NotContains(t, page, "Percentage read")
	assert.NotContains(t, page, `action="/library/books/`+s.aliceBook.ID+`/position"`)
	assert.NotContains(t, page, "Record Reading position")
}

//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookDetailOffersNoPositionForm(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})

	body := getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String()
	t.Run("says there is no position", func(t *testing.T) {
		require.Contains(t, body, "No position yet")
	})
	t.Run("offers no form", func(t *testing.T) {
		require.NotContains(t, body, "Percentage read")
		require.NotContains(t, body, "Page count")
		require.NotContains(t, body, `action="/library/books/`+bookID+`/position"`)
		require.NotContains(t, body, "Record Reading position")
	})
}

func TestThePositionRecordRouteIsGone(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})

	form := url.Values{"csrf_token": {s.cookies[0].Value}, "percent": {"10"}}
	response := perform(t, s.h, http.MethodPost, "/library/books/"+bookID+"/position", form, s.cookies)
	require.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, response.Code)
	require.Contains(t, getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String(), "No position yet", "the request records nothing")
}

func TestThePositionWithdrawRouteIsGone(t *testing.T) {
	t.Parallel()
	s := newChapterSetup(t)
	s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[1]/body/p[1]")

	form := url.Values{"csrf_token": {s.aliceCSRF}}
	response := perform(t, s.h, http.MethodPost, "/library/books/"+s.aliceBook.ID+"/position/withdraw", form, s.aliceCookies)
	require.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, response.Code)
	require.Contains(t, s.alicePage(t), `data-reading-position="43">43%<`, "the position stays")
}

func TestReadingListEntriesShowTheWholePercentWhenThereIsADevicePosition(t *testing.T) {
	t.Parallel()
	s := newChapterSetup(t)

	before := s.readingPage(t, s.aliceCookies)
	assert.NotContains(t, before, "data-reading-position", "no position shows nothing")
	assert.NotContains(t, before, "0% read")

	s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[1]/body/p[1]")
	body := s.readingPage(t, s.aliceCookies)
	assert.Equal(t, 1, strings.Count(body, "data-reading-position"), "only the Book with a position shows one")
	assert.Contains(t, body, `data-reading-position="43"`)
	assert.Contains(t, body, "<strong>43%</strong> read")

	// A Read entry shows it too.
	require.NoError(t, s.store.MarkBookPreviouslyRead(t.Context(), s.alice.ID, s.aliceBook.ID, time.Now()))
	read := getAs(t, s.h, "/reading?history=read", s.aliceCookies).Body.String()
	assert.Contains(t, read, `data-reading-position="43"`)
}

func TestTheCurrentReadingShowsItsDevicePositionWithoutAForm(t *testing.T) {
	t.Parallel()
	s := newChapterSetup(t)
	s.startReading(t, s.alice, s.aliceBook)

	reading := s.readingPage(t, s.aliceCookies)
	require.Contains(t, reading, "No position yet")

	s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[1]/body/p[1]")
	page := s.readingPage(t, s.aliceCookies)
	t.Run("shows the Device position", func(t *testing.T) {
		require.Contains(t, page, "<strong>43%</strong>")
		require.Contains(t, page, "from Palma")
		require.NotContains(t, page, "No position yet")
	})
	t.Run("offers no form", func(t *testing.T) {
		require.NotContains(t, page, "Percentage read")
		require.NotContains(t, page, `action="/library/books/`+s.aliceBook.ID+`/position"`)
		require.NotContains(t, page, "Record Reading position")
	})
}

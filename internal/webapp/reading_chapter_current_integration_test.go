//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// startReading makes the Book the learner's Current reading.
func (s *chapterSetup) startReading(t *testing.T, owner domain.User, book domain.Book) {
	t.Helper()
	require.NoError(t, s.store.SetBookDisposition(t.Context(), owner.ID, book.ID, domain.BookDispositionToRead))
	_, err := s.store.StartCurrentReading(t.Context(), owner.ID, "de", book.ID)
	require.NoError(t, err)
}

func (s *chapterSetup) readingPage(t *testing.T, cookies []*http.Cookie) string {
	t.Helper()
	return getAs(t, s.h, "/de/reading", cookies).Body.String()
}

func TestCurrentReadingShowsTheChapterOfADevicePosition(t *testing.T) {
	t.Parallel()
	s := newChapterSetup(t)
	s.startReading(t, s.alice, s.aliceBook)

	// Each push is the Book's latest report, so the steps run in order.
	t.Run("no position, no chapter", func(t *testing.T) {
		require.NotContains(t, s.readingPage(t, s.aliceCookies), "data-reading-chapter")
	})
	t.Run("a Device position shows its chapter with the Device", func(t *testing.T) {
		s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[5]/body/p[2]/text().0")
		require.Regexp(t, `<strong>43%</strong>\s*· in <span data-reading-chapter>Zweites Kapitel</span>\s*· from Palma`, s.readingPage(t, s.aliceCookies))
	})
	t.Run("only the Current reading's hero carries a chapter", func(t *testing.T) {
		require.Equal(t, 1, strings.Count(s.readingPage(t, s.aliceCookies), "data-reading-chapter"))
	})
	t.Run("a position outside the text still shows the position", func(t *testing.T) {
		s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[2]/body/p[1]")
		require.Contains(t, s.readingPage(t, s.aliceCookies), "<strong>43%</strong>")
	})
	t.Run("a position outside the text shows no chapter", func(t *testing.T) {
		require.NotContains(t, s.readingPage(t, s.aliceCookies), "data-reading-chapter")
	})
}

func TestCurrentReadingShowsNoChapterForAReadingListBook(t *testing.T) {
	t.Parallel()
	s := newChapterSetup(t)
	s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[5]/body/p[2]")
	// Alice's Book is in her Reading list, not her Current reading.
	page := s.readingPage(t, s.aliceCookies)
	t.Run("the list row shows the position", func(t *testing.T) {
		require.Contains(t, page, `data-reading-position="43"`)
	})
	t.Run("Reading's lists load no anchors", func(t *testing.T) {
		require.NotContains(t, page, "data-reading-chapter")
	})
}

func TestANewerManualEntryRemovesTheChapterFromTheCurrentReading(t *testing.T) {
	t.Parallel()
	s := newChapterSetup(t)
	s.startReading(t, s.alice, s.aliceBook)
	s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[1]/body/p[1]")
	require.Contains(t, s.readingPage(t, s.aliceCookies), "in <span data-reading-chapter>Vorwort</span>")

	form := url.Values{"csrf_token": {s.aliceCSRF}, "percent": {"10"}}
	require.Equal(t, http.StatusSeeOther, perform(t, s.h, http.MethodPost, readingPositionURL(s.aliceBook.ID), form, s.aliceCookies).Code)
	page := s.readingPage(t, s.aliceCookies)
	t.Run("the position is the learner's own", func(t *testing.T) {
		require.Contains(t, page, "entered by you")
	})
	t.Run("it shows no chapter", func(t *testing.T) {
		require.NotContains(t, page, "data-reading-chapter")
	})
}

func TestAnotherLearnersDevicePositionShowsNoChapterOnTheCurrentReading(t *testing.T) {
	t.Parallel()
	s := newChapterSetup(t)
	s.startReading(t, s.alice, s.aliceBook)
	s.startReading(t, s.bob, s.bobBook)
	s.pushAs(t, s.bobDevice, kosyncDocument, "/body/DocFragment[5]/body/p[1]")

	alicePage := s.readingPage(t, s.aliceCookies)
	t.Run("Alice has no chapter", func(t *testing.T) {
		require.NotContains(t, alicePage, "data-reading-chapter")
	})
	t.Run("Alice has no position of her own", func(t *testing.T) {
		require.Contains(t, alicePage, "No position yet")
	})
	t.Run("Bob has his own chapter", func(t *testing.T) {
		require.Contains(t, s.readingPage(t, s.bobCookies), "in <span data-reading-chapter>Zweites Kapitel</span>")
	})
}

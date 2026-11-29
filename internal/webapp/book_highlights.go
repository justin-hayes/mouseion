package webapp

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// bookHighlightsPageSize is how many Highlights one page of Book detail lists.
const bookHighlightsPageSize = 20

// BookHighlightsStore lists the Highlights the KOReader plugin sent for a
// Book's linked digests. A nil store leaves Book detail without the Highlights
// section.
type BookHighlightsStore interface {
	// BookHighlights lists the owner's Book's Highlights in reading order: limit
	// of them after skipping offset, and whether more follow.
	BookHighlights(ctx context.Context, owner, bookID string, offset, limit int) (domain.BookHighlightsPage, error)
}

// bookHighlightsView is one page of a Book's Highlights.
type bookHighlightsView struct {
	Page domain.BookHighlightsPage
	// Number is the 1-based page number.
	Number int
	// BookID builds the previous and next links.
	BookID string
	// Failed is set when the Highlights could not be read, so the section says
	// so instead of the whole Book page failing.
	Failed bool
}

// maxBookHighlightsPage bounds the page number so its offset cannot overflow.
const maxBookHighlightsPage = 1_000_000

// bookHighlightsPageNumber is the 1-based page the highlights query parameter
// names: 1 for a missing, malformed or non-positive value, and no more than
// maxBookHighlightsPage.
func bookHighlightsPageNumber(value string) int {
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return 1
	}
	return min(n, maxBookHighlightsPage)
}

// loadBookHighlights reads the page of the Book's Highlights the request names
// with the highlights query parameter. It is empty when the store is absent or
// the Book has none, so the section shows nothing. A failed read is logged and
// marks the view Failed: Highlights are a signal, and the Book page still
// serves.
func (h *Handler) loadBookHighlights(r *http.Request, owner, bookID string) bookHighlightsView {
	if h.services.Store.Highlights == nil {
		return bookHighlightsView{}
	}
	number := bookHighlightsPageNumber(r.URL.Query().Get("highlights"))
	page, err := h.services.Store.Highlights.BookHighlights(r.Context(), owner, bookID, (number-1)*bookHighlightsPageSize, bookHighlightsPageSize)
	if err != nil {
		log.Printf("mouseion: list Highlights of Book %s: %v", bookID, err)
		return bookHighlightsView{BookID: bookID, Failed: true}
	}
	return bookHighlightsView{Page: page, Number: number, BookID: bookID}
}

// bookHighlightsPageURL is the Book detail address that shows the Highlights
// page.
func bookHighlightsPageURL(bookID string, number int) string {
	address := bookDetailURL(bookID)
	if number > 1 {
		address += "?" + url.Values{"highlights": {strconv.Itoa(number)}}.Encode()
	}
	return address + "#book-detail-highlights"
}

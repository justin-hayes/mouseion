package webapp

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// bookLookupsPageSize is how many Lookups one page of Book detail lists.
const bookLookupsPageSize = 20

// BookLookupsStore lists the Lookups the KOReader plugin sent for a Book's
// linked digests. A nil store leaves Book detail without the Lookups section.
type BookLookupsStore interface {
	// BookLookups lists the owner's Book's Lookups, newest first: limit of them
	// after skipping offset, and whether more follow.
	BookLookups(ctx context.Context, owner, bookID string, offset, limit int) (domain.BookLookupsPage, error)
}

// bookLookupsView is one page of a Book's Lookups.
type bookLookupsView struct {
	Page domain.BookLookupsPage
	// Number is the 1-based page number.
	Number int
	// BookID builds the previous and next links.
	BookID string
}

// loadBookLookups reads the page of the Book's Lookups the request names with
// the lookups query parameter. It is nil when the store is absent or the Book
// has no Lookups on that page, so the section shows nothing.
func (h *Handler) loadBookLookups(r *http.Request, owner, bookID string) (*bookLookupsView, error) {
	if h.services.Store.Lookups == nil {
		return nil, nil
	}
	number := 1
	if n, err := strconv.Atoi(r.URL.Query().Get("lookups")); err == nil && n > 1 {
		number = n
	}
	page, err := h.services.Store.Lookups.BookLookups(r.Context(), owner, bookID, (number-1)*bookLookupsPageSize, bookLookupsPageSize)
	if err != nil {
		return nil, err
	}
	if len(page.Lookups) == 0 && number == 1 {
		return nil, nil
	}
	return &bookLookupsView{Page: page, Number: number, BookID: bookID}, nil
}

// bookLookupsPageURL is the Book detail address that shows the Lookups page.
func bookLookupsPageURL(bookID string, number int) string {
	address := bookDetailURL(bookID)
	if number > 1 {
		address += "?" + url.Values{"lookups": {strconv.Itoa(number)}}.Encode()
	}
	return address + "#book-detail-lookups"
}

// lookupEmphasis is the text a Lookup emphasises in its context: the selection,
// or the word when the plugin sent no selection.
func lookupEmphasis(l domain.BookLookup) string {
	if l.Selection != "" {
		return l.Selection
	}
	return l.Word
}

// lookupShowsWord reports whether the Lookup lists its word beside the context:
// the word differs from the text emphasised.
func lookupShowsWord(l domain.BookLookup) bool {
	return l.Word != lookupEmphasis(l)
}

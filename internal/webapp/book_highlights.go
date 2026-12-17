package webapp

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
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
	// StudyLanguage is the Book's language when it is one of the learner's active
	// study languages, and so Sentence study can show its sentences. Empty offers
	// no study link.
	StudyLanguage string
	// Failed is set when the Highlights could not be read, so the section says
	// so instead of the whole Book page failing.
	Failed bool
	// Carry is the other lists' parameters the page links keep.
	Carry url.Values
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
func (h *Handler) loadBookHighlights(r *http.Request, owner, bookID, bookLanguage string) bookHighlightsView {
	if h.services.Store.Highlights == nil {
		return bookHighlightsView{}
	}
	number := bookHighlightsPageNumber(r.URL.Query().Get("highlights"))
	page, err := h.services.Store.Highlights.BookHighlights(r.Context(), owner, bookID, (number-1)*bookHighlightsPageSize, bookHighlightsPageSize)
	if err != nil {
		log.Printf("mouseion: list Highlights of Book %s: %v", bookID, err)
		return bookHighlightsView{BookID: bookID, Failed: true}
	}
	view := bookHighlightsView{Page: page, Number: number, BookID: bookID}
	if language := canonicalization.NormalizeLanguage(bookLanguage); shellViewFromContext(r.Context()).hasLanguage(language) {
		view.StudyLanguage = language
	}
	return view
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

// bookHighlightsPagerURL is the Highlights page link of Book detail, carrying
// the other lists' parameters. bookHighlightsPageURL stays the plain address,
// which Sentence study accepts as its return.
func bookHighlightsPagerURL(view bookHighlightsView, number int) string {
	return bookHighlightsPageRequest(view, number) + "#book-detail-highlights"
}

// bookHighlightsPageRequest is bookHighlightsPagerURL without the fragment,
// for htmx, which would otherwise scroll to the section after paging it in
// place.
func bookHighlightsPageRequest(view bookHighlightsView, number int) string {
	own := url.Values{}
	if number > 1 {
		own.Set("highlights", strconv.Itoa(number))
	}
	return bookDetailAddress(view.BookID, own, view.Carry, "")
}

// highlightUnresolvedText says why a Highlight is not tied to the Book's text,
// or that it has not been tried yet. A Book with no text points to the way to
// get it.
func highlightUnresolvedText(resolution domain.HighlightResolution) string {
	if !resolution.Tried {
		return "Waiting to be matched to the Book's text"
	}
	switch resolution.Reason {
	case domain.HighlightNoText:
		return "Needs the Book's text: add it to To Read"
	case domain.HighlightNoAnalysis:
		return "Waiting for the Book's analysis"
	case domain.HighlightNoLink:
		return "Not linked to a Book"
	case domain.HighlightCrossesChapters:
		return "Runs across chapters"
	case domain.HighlightOutsideAnalysedText:
		return "Outside the analysed text"
	case domain.HighlightTextEdited:
		return "Text edited on the device"
	case domain.HighlightAmbiguous:
		return "Matches more than once in the Book's text"
	case domain.HighlightNotFound:
	}
	return "Not found in the Book's text"
}

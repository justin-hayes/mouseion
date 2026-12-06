package webapp

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// BookReadSpansStore reads how many of a Book's linked Read spans are unplaced
// in its current analysis, by reason. A nil store leaves Book detail without the
// Read spans line.
type BookReadSpansStore interface {
	// BookReadSpans is the owner's Book's unplaced Read spans in its current
	// analysis, by reason. Spans still waiting for placement are not counted.
	BookReadSpans(ctx context.Context, owner, bookID string) (domain.BookReadSpans, error)
}

// bookReadSpansView is a Book's unplaced Read spans: the reasons and how many
// spans each one explains.
type bookReadSpansView struct {
	Counts []bookReadSpanReasonCount
	Total  int
	// Failed is set when the summary could not be read, so the line says so
	// instead of the whole Book page failing.
	Failed bool
}

// bookReadSpanReasonCount is one reason and its count, with the words the line
// names it by.
type bookReadSpanReasonCount struct {
	Label string
	Count int
}

// loadBookReadSpans reads the Book's unplaced Read spans. It is empty when the
// store is absent or every span is placed, so the line shows nothing. A failed
// read is logged and marks the view Failed: Read spans are a signal, and the
// Book page still serves.
func (h *Handler) loadBookReadSpans(r *http.Request, owner, bookID string) bookReadSpansView {
	if h.services.Store.ReadSpans == nil {
		return bookReadSpansView{}
	}
	spans, err := h.services.Store.ReadSpans.BookReadSpans(r.Context(), owner, bookID)
	if err != nil {
		log.Printf("mouseion: read unplaced Read spans of Book %s: %v", bookID, err)
		return bookReadSpansView{Failed: true}
	}
	view := bookReadSpansView{}
	for _, count := range spans.Unplaced {
		if count.Count <= 0 {
			continue
		}
		view.Counts = append(view.Counts, bookReadSpanReasonCount{
			Label: readSpanReasonLabel(count.Reason), Count: count.Count,
		})
		view.Total += count.Count
	}
	return view
}

// readSpanReasonLabel is how the Book detail line names a reason.
func readSpanReasonLabel(reason domain.ReadSpanUnplacedReason) string {
	switch reason {
	case domain.ReadSpanAnotherFile:
		return "another file"
	case domain.ReadSpanClassicalFile:
		return "classical file"
	case domain.ReadSpanNoAnalysis:
		return "no analysis yet"
	case domain.ReadSpanOutsideAnalysedText:
		return "outside the analysed text"
	case domain.ReadSpanTooCoarse:
		return "position too coarse"
	case domain.ReadSpanEndsOutOfOrder:
		return "ends out of order"
	}
	return string(reason)
}

// Summary is the line Book detail shows: the total and the count by reason, as
// "12 reading stretches couldn't be placed: another file (8), position too
// coarse (4)".
func (v bookReadSpansView) Summary() string {
	parts := make([]string, len(v.Counts))
	for i, count := range v.Counts {
		parts[i] = fmt.Sprintf("%s (%d)", count.Label, count.Count)
	}
	stretch := "reading stretches"
	if v.Total == 1 {
		stretch = "reading stretch"
	}
	return fmt.Sprintf("%d %s couldn't be placed: %s", v.Total, stretch, strings.Join(parts, ", "))
}

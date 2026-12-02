package webapp

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// BookReadingShareStore reads what the learner read of a Book: each selected
// unit's share and last read time, from the placed pieces of the Book's linked
// Read spans. A nil store leaves Book detail without the What you've read
// section.
type BookReadingShareStore interface {
	// BookReadingShare is the owner's Book's selected units in reading order,
	// each with the share of its text read and when it was last read, and the
	// Book's total share. It is empty when the Book has no counting placed span
	// in its current analysis.
	BookReadingShare(ctx context.Context, owner, bookID string) (domain.BookReadingShare, error)
}

// bookReadingShareView is a Book's "What you've read": its selected units with
// their shares and last read times, and the total.
type bookReadingShareView struct {
	Units []bookReadingShareUnit
	Total int
	// Failed is set when what was read could not be read, so the section says so
	// instead of the whole Book page failing.
	Failed bool
}

// bookReadingShareUnit is one selected unit's share of what was read.
type bookReadingShareUnit struct {
	Title string
	Share int
	// LastRead is when a counting Read span last showed the unit; the zero time
	// means none did.
	LastRead time.Time
}

// loadBookReadingShare reads what the learner read of the Book. It is empty when
// the store is absent or the Book has no counting placed span in its current
// analysis, so the section shows nothing. A failed read is logged and marks the
// view Failed: what was read is a signal, and the Book page still serves.
func (h *Handler) loadBookReadingShare(r *http.Request, owner, bookID string) bookReadingShareView {
	if h.services.Store.ReadingShare == nil {
		return bookReadingShareView{}
	}
	share, err := h.services.Store.ReadingShare.BookReadingShare(r.Context(), owner, bookID)
	if err != nil {
		log.Printf("mouseion: read what was read of Book %s: %v", bookID, err)
		return bookReadingShareView{Failed: true}
	}
	view := bookReadingShareView{Total: share.Total}
	for _, unit := range share.Units {
		view.Units = append(view.Units, bookReadingShareUnit{Title: unit.Title, Share: unit.Share, LastRead: unit.LastRead})
	}
	return view
}

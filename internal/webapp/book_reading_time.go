package webapp

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// BookReadingTimeStore reads a Book's Reading time from the Page visits the
// KOReader plugin sent for its linked digests. A nil store leaves Book detail
// without the Reading time section.
type BookReadingTimeStore interface {
	// BookReadingTime is the owner's Book's Reading time and how many Page
	// visits it sums.
	BookReadingTime(ctx context.Context, owner, bookID string) (domain.BookReadingTime, error)
}

// bookReadingTimeView is a Book's Reading time.
type bookReadingTimeView struct {
	Time domain.BookReadingTime
	// Failed is set when the Reading time could not be read, so the section says
	// so instead of the whole Book page failing.
	Failed bool
}

// loadBookReadingTime reads the Book's Reading time. It is empty when the
// store is absent or the Book has no Page visits, so the section shows nothing.
// A failed read is logged and marks the view Failed: Reading time is a signal,
// and the Book page still serves.
func (h *Handler) loadBookReadingTime(r *http.Request, owner, bookID string) bookReadingTimeView {
	if h.services.Store.ReadingTime == nil {
		return bookReadingTimeView{}
	}
	readingTime, err := h.services.Store.ReadingTime.BookReadingTime(r.Context(), owner, bookID)
	if err != nil {
		log.Printf("mouseion: read Reading time of Book %s: %v", bookID, err)
		return bookReadingTimeView{Failed: true}
	}
	return bookReadingTimeView{Time: readingTime}
}

// readingDuration is a Reading time as hours and minutes, rounded down to the
// minute: "5 h 12 min", "1 h", "42 min", and "under 1 min" for less.
func readingDuration(d time.Duration) string {
	minutes := int(d / time.Minute)
	hours, minutes := minutes/60, minutes%60
	switch {
	case hours > 0 && minutes > 0:
		return fmt.Sprintf("%d h %d min", hours, minutes)
	case hours > 0:
		return fmt.Sprintf("%d h", hours)
	case minutes > 0:
		return fmt.Sprintf("%d min", minutes)
	}
	return "under 1 min"
}

// readingDurationISO is the duration in the form a <time> element takes.
func readingDurationISO(d time.Duration) string {
	seconds := int(d / time.Second)
	return fmt.Sprintf("PT%dH%dM%dS", seconds/3600, seconds%3600/60, seconds%60)
}

package webapp

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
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
	// BookReadingDays is the owner's Book's Reading days: limit days after
	// skipping offset, newest first, with the day count and the last day.
	BookReadingDays(ctx context.Context, owner, bookID string, offset, limit int) (domain.BookReadingDays, error)
}

// bookReadingDaysPageSize is how many Reading days one page of Book detail
// lists.
const bookReadingDaysPageSize = 10

// maxBookReadingDaysPage bounds the page number so its offset cannot overflow.
const maxBookReadingDaysPage = 1_000_000

// bookReadingDaysPageNumber is the 1-based page the reading_days query
// parameter names: 1 for a missing, malformed or non-positive value, and no
// more than maxBookReadingDaysPage.
func bookReadingDaysPageNumber(value string) int {
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return 1
	}
	return min(n, maxBookReadingDaysPage)
}

// bookReadingDaysPageURL is the Book detail address that shows the Reading
// days page, carrying the other lists' parameters. Its fragment brings a full
// page load to the section.
func bookReadingDaysPageURL(view bookReadingTimeView, number int) string {
	return bookReadingDaysPageRequest(view, number) + "#book-detail-reading-time"
}

// bookReadingDaysPageRequest is bookReadingDaysPageURL without the fragment,
// for htmx, which would otherwise scroll to the section after paging it in
// place.
func bookReadingDaysPageRequest(view bookReadingTimeView, number int) string {
	own := url.Values{}
	if number > 1 {
		own.Set("reading_days", strconv.Itoa(number))
	}
	return bookDetailAddress(view.BookID, own, view.Carry, "")
}

// bookReadingTimeView is a Book's Reading time.
type bookReadingTimeView struct {
	Time domain.BookReadingTime
	// Days is one page of the Book's Reading days.
	Days domain.BookReadingDays
	// Number is the 1-based page number of Days.
	Number int
	// BookID builds the previous and next links.
	BookID string
	// Failed is set when the Reading time could not be read, so the section says
	// so instead of the whole Book page failing.
	Failed bool
	// DaysFailed is set when only the Reading days could not be read: the Reading
	// time still shows, and the list says it could not be loaded.
	DaysFailed bool
	// Carry is the other lists' parameters the page links keep.
	Carry url.Values
}

// loadBookReadingTime reads the Book's Reading time and the page of its
// Reading days the reading_days query parameter names. It is empty when the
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
	if readingTime.Visits == 0 {
		return bookReadingTimeView{}
	}
	number := bookReadingDaysPageNumber(r.URL.Query().Get("reading_days"))
	days, err := h.services.Store.ReadingTime.BookReadingDays(r.Context(), owner, bookID, (number-1)*bookReadingDaysPageSize, bookReadingDaysPageSize)
	if err != nil {
		log.Printf("mouseion: read Reading days of Book %s: %v", bookID, err)
		return bookReadingTimeView{Time: readingTime, DaysFailed: true}
	}
	return bookReadingTimeView{Time: readingTime, Days: days, Number: number, BookID: bookID}
}

// readingDayDate is a Reading day, YYYY-MM-DD, as a long date.
func readingDayDate(day string) string {
	parsed, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return parsed.Format("January 2, 2006")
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

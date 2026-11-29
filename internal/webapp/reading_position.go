package webapp

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// readingPositionRefusalCopy maps each stable refusal reason to learner copy.
var readingPositionRefusalCopy = map[domain.PositionRefusalError]string{
	domain.ErrPositionMissing:             "Enter a page and the page count, or a percentage from 0 to 100, to record your Reading position.",
	domain.ErrPositionNotANumber:          "Enter the percentage as a number from 0 to 100 with at most one decimal place, such as 35 or 35.5.",
	domain.ErrPositionOutOfRange:          "A percentage must be from 0 to 100.",
	domain.ErrPositionPageNotANumber:      "Enter the page as a whole number, such as 120.",
	domain.ErrPositionPageOutOfRange:      "The page must be from 0 to the page count.",
	domain.ErrPositionPageCountNotANumber: "Enter the page count as a whole number, such as 340, along with the page.",
	domain.ErrPositionPageCountTooSmall:   "The page count must be at least 1.",
	domain.ErrPositionPageCountTooLarge:   "That page count is too large. Enter the number of pages in the Book.",
}

// Query keys that carry a refused entry back to the page it came from. They are prefixed
// because the word list already owns the "page" key.
const (
	positionPageKey      = "position_page"
	positionPageCountKey = "position_page_count"
	positionPercentKey   = "percent"
)

// needsBookText reports that Book detail should say a Previously read Book
// needs its text: its Reading position is a device report that could show a
// chapter, and the Book has no text to find it in. It is a signal only; every
// other reason a chapter is missing says nothing.
func needsBookText(book domain.MyBook) bool {
	position := book.ReadingPosition
	return position != nil &&
		book.WorkflowBucket() == domain.MyBookBucketRead &&
		book.LatestCompletionSource == domain.ReadingCompletionPreviouslyRead &&
		position.Source == domain.PositionSourceProgressSync &&
		position.ChapterRefusal == domain.ErrChapterNoText
}

// readingPositionInput is what the Reading position form shows in its fields.
type readingPositionInput struct {
	Page, PageCount, Percent string
}

// readingPositionInputFrom fills the form. After a refusal it refills what the
// learner typed from the query; otherwise it offers the Book's remembered page
// count (zero when none) and leaves the rest empty.
func readingPositionInputFrom(query url.Values, rememberedPageCount int) readingPositionInput {
	if query.Has(positionPageKey) || query.Has(positionPageCountKey) || query.Has(positionPercentKey) {
		return readingPositionInput{
			Page: query.Get(positionPageKey), PageCount: query.Get(positionPageCountKey), Percent: query.Get(positionPercentKey),
		}
	}
	if rememberedPageCount > 0 {
		return readingPositionInput{PageCount: strconv.Itoa(rememberedPageCount)}
	}
	return readingPositionInput{}
}

// withdrawReadingPosition undoes the learner's last manual entry for a Book in
// their Reading. It needs no confirmation: the previous position returns.
func (h *Handler) withdrawReadingPosition(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	owner := user(r).ID
	book, ok := h.bookDetail(w, r, owner, r.PathValue("id"))
	if !ok {
		return
	}
	bookID := book.Book.ID
	err := h.services.Store.Positions.WithdrawManualPosition(r.Context(), owner, bookID)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, domain.ErrNothingToUndo):
		redirect(w, r, bookDetailURL(bookID)+"?"+url.Values{"error": {"There is no entry to undo."}}.Encode())
	case errors.Is(err, domain.ErrLatestPositionNotManual):
		redirect(w, r, bookDetailURL(bookID)+"?"+url.Values{"error": {"The latest Reading position was not entered by you, so it cannot be undone."}}.Encode())
	case err != nil:
		fail(w, err)
	default:
		redirect(w, r, bookDetailURL(bookID)+"?"+url.Values{"message": {"Last entry undone."}}.Encode())
	}
}

// recordReadingPosition records the learner's page and page count, or
// percentage, as a manual Position report for a Book in their Reading. A refusal
// returns to the page the form came from (Book detail or Reading) with its reason and the entered values, so the form
// is refilled.
func (h *Handler) recordReadingPosition(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	owner := user(r).ID
	book, ok := h.bookDetail(w, r, owner, r.PathValue("id"))
	if !ok {
		return
	}
	bookID := book.Book.ID
	input := readingPositionInput{Page: r.FormValue("page"), PageCount: r.FormValue("page_count"), Percent: r.FormValue("percent")}
	entry, err := domain.PositionFromEntry(input.Page, input.PageCount, input.Percent)
	if refusal, ok := errors.AsType[domain.PositionRefusalError](err); ok {
		query := url.Values{
			"error": {readingPositionRefusalCopy[refusal]}, positionPageKey: {input.Page},
			positionPageCountKey: {input.PageCount}, positionPercentKey: {input.Percent},
		}
		redirect(w, r, bookActionPath(r, bookID)+"?"+query.Encode())
		return
	}
	err = h.services.Store.Positions.RecordManualPosition(r.Context(), owner, bookID, entry, h.now())
	switch {
	case errors.Is(err, domain.ErrNotFound):
		http.NotFound(w, r)
	case err != nil:
		fail(w, err)
	default:
		bookActionRedirect(w, r, bookID, "message", "Reading position recorded.")
	}
}

// devicePositionName is the Device a device report came from, or a plain
// "a device" when its name is unknown.
func devicePositionName(position *domain.ReadingPosition) string {
	if position.DeviceName == "" {
		return "a device"
	}
	return position.DeviceName
}

// documentLinkDevice is the Device that last pushed a linked digest.
func documentLinkDevice(link domain.BookDocumentLink) string {
	if link.DeviceName == "" {
		return "no push yet"
	}
	return link.DeviceName
}

// documentLinkHow says how a Document link was made.
func documentLinkHow(how domain.LinkHow) string {
	if how == domain.LinkConfirmed {
		return "linked by you"
	}
	return "linked automatically"
}

// positionAge is how long before now a report was recorded: "just now" under a
// minute, then whole minutes, hours or days, and the date after a week. A time
// ahead of now reads as "just now".
func positionAge(recordedAt, now time.Time) string {
	age := now.Sub(recordedAt)
	switch {
	case age < time.Minute:
		return "just now"
	case age < time.Hour:
		return pluralAge(int(age/time.Minute), "minute")
	case age < 24*time.Hour:
		return pluralAge(int(age/time.Hour), "hour")
	case age < 7*24*time.Hour:
		return pluralAge(int(age/(24*time.Hour)), "day")
	}
	return recordedAt.UTC().Format("January 2, 2006")
}

func pluralAge(n int, unit string) string {
	if n == 1 {
		return "1 " + unit + " ago"
	}
	return fmt.Sprintf("%d %ss ago", n, unit)
}

package webapp

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// readingPositionRefusalCopy maps each stable refusal reason to learner copy.
var readingPositionRefusalCopy = map[domain.PositionRefusalError]string{
	domain.ErrPositionMissing:    "Enter a percentage from 0 to 100 to record your Reading position.",
	domain.ErrPositionNotANumber: "Enter the percentage as a number from 0 to 100 with at most one decimal place, such as 35 or 35.5.",
	domain.ErrPositionOutOfRange: "A percentage must be from 0 to 100.",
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

// recordReadingPosition records the learner's percentage as a manual Position
// report for a Book in their Reading. A refusal returns to the Book detail with
// its reason and the entered percentage, so the form is refilled.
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
	input := r.FormValue("percent")
	fraction, err := domain.PositionFromPercentage(input)
	if refusal, ok := errors.AsType[domain.PositionRefusalError](err); ok {
		query := url.Values{"error": {readingPositionRefusalCopy[refusal]}, "percent": {input}}
		redirect(w, r, bookDetailURL(bookID)+"?"+query.Encode())
		return
	}
	err = h.services.Store.Positions.RecordManualPosition(r.Context(), owner, bookID, fraction, h.now())
	switch {
	case errors.Is(err, domain.ErrNotFound):
		http.NotFound(w, r)
	case err != nil:
		fail(w, err)
	default:
		bookActionRedirect(w, r, bookID, "message", "Reading position recorded.")
	}
}

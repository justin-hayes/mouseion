package webapp

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// boostBook boosts a Book (ADR 0141): it records a Boost of up to
// domain.BoostSize of the Book's most frequent words and Idioms not in study,
// with no confirmation step, and returns to where the form was posted from with
// how many were boosted. A Book that cannot be boosted is refused with its
// reason and nothing is recorded. This does not change Study's order.
func (h *Handler) boostBook(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	if h.services.Store.Study == nil {
		http.NotFound(w, r)
		return
	}
	owner, bookID := user(r).ID, r.PathValue("id")
	// A Book removed from Reading has no Reading detail, yet it is refused with
	// its reason rather than as unknown: the store decides, and a Book it does
	// not know is not found.
	detail, err := h.services.Store.MyBooks.GetBookDetail(r.Context(), owner, bookID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		fail(w, err)
		return
	}
	idiomIndex := ""
	if err == nil {
		bookID = detail.Book.ID
		if language := bookStudyLanguage(detail); language != "" && h.services.Study != nil {
			idiomIndex = h.services.Study.IdiomIndexVersion(language)
		}
	}
	boost, err := h.services.Store.Study.StartStudyBoost(r.Context(), owner, bookID, idiomIndex, h.now())
	switch {
	case errors.Is(err, domain.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, domain.ErrBoostNotInReading):
		// The Book's detail page no longer exists, so the reason is shown on Reading.
		redirect(w, r, readingPagePath(r.Context())+"?error="+url.QueryEscape(boostRefusalMessage(err)))
	case isBoostRefusal(err):
		bookActionRedirect(w, r, bookID, "error", boostRefusalMessage(err))
	case err != nil:
		fail(w, err)
	default:
		bookActionRedirect(w, r, bookID, "message", boostedMessage(len(boost.Items)))
	}
}

// isBoostRefusal reports whether err is one of the reasons a Boost is refused.
func isBoostRefusal(err error) bool {
	return errors.Is(err, domain.ErrBoostNotInReading) || errors.Is(err, domain.ErrBoostNoLanguage) ||
		errors.Is(err, domain.ErrBoostNoAnalysis) || errors.Is(err, domain.ErrBoostNothingLeft)
}

// boostRefusalMessage is a refusal as a sentence for the page.
func boostRefusalMessage(err error) string {
	reason := err.Error()
	return strings.ToUpper(reason[:1]) + reason[1:] + "."
}

// boostedMessage says how many words a new Boost lists.
func boostedMessage(count int) string {
	if count == 1 {
		return "Boosted 1 word."
	}
	return fmt.Sprintf("Boosted %d words.", count)
}

// boostProgressText is a Boost's progress: how many of its items are done (in study, dropped or unpreparable).
func boostProgressText(boost domain.BoostProgress) string {
	return fmt.Sprintf("%d of %d in study", boost.Done, boost.Total)
}

// loadBookBoosts reads the Book's active Boosts for its detail page. A store
// without Study has none.
func (h *Handler) loadBookBoosts(r *http.Request, owner, bookID string) ([]domain.BoostProgress, error) {
	if h.services.Store.Study == nil {
		return nil, nil
	}
	return h.services.Store.Study.ListStudyBoostsForBook(r.Context(), owner, bookID)
}

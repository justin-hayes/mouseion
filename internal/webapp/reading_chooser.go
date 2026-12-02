package webapp

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/readingintent"
)

// vocabularyCountsUpdatingDescription explains why a Book shows no coverage
// while its effective vocabulary counts are rebuilt.
// redirectMyBooksFeedback sends a retired Reading address to Reading in the
// request's study language, keeping the message or error it carried.
func redirectMyBooksFeedback(w http.ResponseWriter, r *http.Request, query url.Values) {
	feedback := url.Values{}
	for _, key := range []string{"message", "error"} {
		if value := query.Get(key); value != "" {
			feedback.Set(key, value)
		}
	}
	location := readingPagePath(r.Context())
	if encoded := feedback.Encode(); encoded != "" {
		location += "?" + encoded
	}
	redirect(w, r, location)
}

// switchReadingPage retires the Switch page: Reading is the one Reading
// surface.
func (h *Handler) switchReadingPage(w http.ResponseWriter, r *http.Request) {
	redirectMyBooksFeedback(w, r, r.URL.Query())
}

// endCurrentReading ends the language's current reading. It needs no live
// analysis, so End stays available when the Book's analysis is missing or
// stale, and it takes no confirmation token (ADR 0136 §4).
func (h *Handler) endCurrentReading(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	owner := user(r).ID
	language := pageLanguage(r)
	if language == "" {
		redirect(w, r, readingPagePath(r.Context())+"?error="+url.QueryEscape("Choose a study language and refresh Reading before ending the current reading."))
		return
	}
	current, err := h.services.Store.Reading.GetCurrentReading(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	err = h.services.Store.Reading.EndCurrentReading(r.Context(), owner, language)
	if errors.Is(err, domain.ErrNotFound) {
		redirect(w, r, readingPagePath(r.Context())+"?error="+url.QueryEscape(noCurrentReadingMessage))
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	redirect(w, r, readingPagePath(r.Context())+"?message="+url.QueryEscape("Reading ended. "+h.currentReadingBookTitle(r.Context(), owner, current.BookID)+" stays in To Read; its analysis and history are preserved. Choose a Book when you are ready."))
}

const noCurrentReadingMessage = "There is no current reading. Choose a book from Reading."

func (h *Handler) reanalyzeToReadBook(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	owner := user(r).ID
	bookID := r.PathValue("id")
	if !h.adoptBookLanguageOrFail(w, r, owner, bookID) {
		return
	}
	intent, err := h.readingIntentModule()
	if err != nil {
		fail(w, err)
		return
	}
	outcome, err := intent.Retry(r.Context(), owner, bookID)
	if err != nil {
		fail(w, err)
		return
	}
	switch outcome.Kind {
	case readingintent.OutcomeNotFound:
		http.NotFound(w, r)
		return
	default:
	}
	message, isError := retryMessage(outcome)
	queryParam := "message"
	if isError {
		queryParam = "error"
	}
	bookActionRedirect(w, r, bookID, queryParam, message)
}

// analysisCouldNotStartMessage is the retry sentence for a submission that
// failed without a stable cause.
const analysisCouldNotStartMessage = "Analysis could not be started. The To Read choice is retained. Review current book content in Reading and try again."

// retryMessage maps a Retry outcome to the learner-facing sentence and whether
// it is an error. An EPUB Book reports the same plain confirmation whether
// acquisition was queued now or is already running.
func retryMessage(outcome readingintent.Outcome) (message string, isError bool) {
	switch outcome.Kind {
	case readingintent.OutcomePreparationUnavailable:
		return "Classical preparation is unavailable.", true
	case readingintent.OutcomeAlreadyCurrent:
		return "The analysis is already current.", false
	case readingintent.OutcomeJobQueued:
		switch {
		case outcome.Route == readingintent.RouteClassical:
			return fmt.Sprintf("Preparation job #%d submitted.", outcome.JobNumber), false
		case outcome.Acquisition:
			return epubPreparationConfirmation, false
		default:
			return fmt.Sprintf("Analysis job #%d submitted.", outcome.JobNumber), false
		}
	case readingintent.OutcomeLegacyRows:
		return classical.LegacyRowsReason, true
	case readingintent.OutcomeWithdrawnDefinition:
		return classicalWithdrawnRefusal, true
	case readingintent.OutcomeSourceRefused:
		return classicalSourceMismatchRefusal, true
	case readingintent.OutcomeCouldNotStart:
		if outcome.Route == readingintent.RouteClassical {
			return "Preparation could not be started. Retry when ready.", true
		}
		return analysisCouldNotStartMessage, true
	case readingintent.OutcomeNoUsableEPUBUnits:
		return "The current source has no usable EPUB units. The To Read choice is retained; analysis is unavailable.", true
	default:
		// Retry returns only the kinds above; a new kind must be mapped here.
		return analysisCouldNotStartMessage, true
	}
}

// pageLanguage is the study language the Reading page that posted the form was
// about, falling back to the active study language. It names a language, not a
// commitment, so Finish and End act on the language the learner saw even when
// another tab has moved the Last study language.
func pageLanguage(r *http.Request) string {
	if language := strings.TrimSpace(r.FormValue("language")); language != "" {
		// The action also returns to that language, whatever the Last study
		// language is (ADR 0131).
		if view := shellViewFromContext(r.Context()); view.hasLanguage(language) {
			view.PageLanguage = language
		}
		return language
	}
	language, _ := activeStudyLanguageForContext(r.Context())
	return language
}

package webapp

import (
	"context"
	"errors"
	"fmt"
	"log"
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
		h.boostedRedirect(w, r, owner, bookID, boost)
	}
}

// boostedRedirect confirms a new Boost. A Boost is allowed in any Study status,
// but one in a language that is not Acquiring waits (ADR 0145), and the message
// says so.
func (h *Handler) boostedRedirect(w http.ResponseWriter, r *http.Request, owner, bookID string, boost domain.Boost) {
	message := boostedMessage(len(boost.Items))
	if boost.Language != "" {
		// The Boost is saved: a failed lookup only drops the waiting detail.
		status, err := h.studyStatus(r.Context(), owner, boost.Language)
		if err != nil {
			log.Printf("mouseion: read study status for the Boost confirmation: %v", err)
		} else if status != domain.StudyStatusAcquiring {
			name, err := h.languageDisplayName(r.Context(), owner, boost.Language)
			if err != nil {
				log.Printf("mouseion: read language name for the Boost confirmation: %v", err)
			}
			message = boostedWaitingMessage(len(boost.Items), boostWaitingText(name, status))
		}
	}
	bookActionRedirect(w, r, bookID, "message", message)
}

// languageDisplayName is the language's name as the learner's study languages
// list it, or its code when it is not listed.
func (h *Handler) languageDisplayName(ctx context.Context, owner, language string) (string, error) {
	languages, err := h.services.Store.Shell.ListStudyLanguages(ctx, owner)
	if err != nil {
		return language, err
	}
	for _, studyLanguage := range languages {
		if studyLanguage.Language == language && studyLanguage.DisplayName != "" {
			return studyLanguage.DisplayName, nil
		}
	}
	return language, nil
}

// boostWaitingText says a Boost waits because its language is not Acquiring,
// for example "Waiting: German is Maintaining".
func boostWaitingText(languageLabel string, status domain.StudyStatus) string {
	return fmt.Sprintf("Waiting: %s is %s", languageLabel, status.Label())
}

// boostedWaitingMessage is boostedMessage for a Boost that waits.
func boostedWaitingMessage(count int, waiting string) string {
	return boostedMessage(count) + " " + waiting + "."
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

// boostProgressText is a Boost's progress: how many of its items are done (in
// study, dropped or unpreparable), as "14 of 50".
func boostProgressText(boost domain.BoostProgress) string {
	return fmt.Sprintf("%d of %d", boost.Done, boost.Total)
}

// boostRemoveLabel names a Boost's Remove control for assistive technology. A
// Book with one Boost is named by its title; one with several adds the Boost's
// place among them, the oldest first, so no two controls share a name.
func boostRemoveLabel(boosts []domain.BoostProgress, index int) string {
	boost := boosts[index]
	total, place := 0, 0
	for i, other := range boosts {
		if other.BookID != boost.BookID {
			continue
		}
		total++
		if i > index { // the list is newest first, so later entries are older
			place++
		}
	}
	label := "the Boost of " + boost.BookTitle
	if total > 1 {
		label += fmt.Sprintf(" (Boost %d of %d for this Book)", place+1, total)
	}
	return label
}

// loadBookBoosts reads the Book's active Boosts for its detail page. A store
// without Study has none.
func (h *Handler) loadBookBoosts(r *http.Request, owner, bookID string) ([]domain.BoostProgress, error) {
	if h.services.Store.Study == nil {
		return nil, nil
	}
	return h.services.Store.Study.ListStudyBoostsForBook(r.Context(), owner, bookID, h.idiomsActive)
}

// idiomsActive reports whether the language's Idiom switch is on. A Boost's
// Idioms count as done while it is off, as the stream cannot offer them.
func (h *Handler) idiomsActive(language string) bool {
	return h.services.Study != nil && h.services.Study.IdiomsActive(language)
}

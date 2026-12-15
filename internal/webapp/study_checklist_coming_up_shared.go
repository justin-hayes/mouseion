package webapp

import (
	"context"
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyPrimerSessionParam is the hidden field, and the session view's query
// parameter, that carries one Primer session's ID. Every continuation request of
// a session carries it, so the server addresses the session it started rather
// than "the latest" (ADR 0190 §3).
const studyPrimerSessionParam = "session"

// studyChecklistComingUpStore is what the Coming-up picker reads: the
// learner's progress, the span's signals and material, and the facts selection
// reads.
type studyChecklistComingUpStore interface {
	ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error)
	primerOfferStore
}

// studyChecklistComingUpStartStore is what starting a Coming-up session reads
// and writes.
type studyChecklistComingUpStartStore interface {
	studyChecklistComingUpStore
	primerSessionStore
}

// studyBookTitle is a Book's title for the Coming-up picker. A failed read
// leaves the name out rather than failing the page, as a degraded Checklist
// figure does.
func (h *Handler) studyBookTitle(ctx context.Context, owner, bookID string) string {
	book, err := h.services.Store.Reading.GetBook(ctx, owner, bookID)
	if err != nil {
		log.Printf("mouseion: load Checklist Coming-up source Book: %v", err)
		return ""
	}
	return strings.TrimSpace(book.Title)
}

// studySessionFormBack reads the session a Primer form was scoped to and checks
// the posted card belongs to it. scoped is false for a form that carries no
// session, which keeps its own return page. ok is false when the session is not
// the learner's or the card is not in it, so a cross-session submission changes
// nothing.
func (h *Handler) studySessionFormBack(ctx context.Context, store primerSessionStore, owner, language string, r *http.Request) (back string, scoped, ok bool) {
	sessionID := strings.TrimSpace(r.FormValue(studyPrimerSessionParam))
	if sessionID == "" {
		return "", false, true
	}
	if _, err := store.StudyPrimerSession(ctx, owner, language, sessionID); err != nil {
		return "", true, false
	}
	if cardID := strings.TrimSpace(r.FormValue("card")); cardID != "" {
		cards, err := store.StudyPrimerSessionCards(ctx, owner, language, sessionID)
		if err != nil {
			return "", true, false
		}
		if !slices.ContainsFunc(cards, func(card domain.StudyPrimerCard) bool { return card.ID == cardID }) {
			return "", true, false
		}
	}
	return studyChecklistComingUpSessionPath(language, sessionID), true, true
}

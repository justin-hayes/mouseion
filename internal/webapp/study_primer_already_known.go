package webapp

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyPrimerTurnedParam carries the rendered view on every Primer card form:
// studyPrimerFrontValue when the card's front is shown, studyPrimerTurnedValue
// when its Gloss is. Already known is refused unless the form says the front,
// because a recognition claim made after seeing the meaning is not the claim
// Screening trusts (ADR 0190 §5).
const (
	studyPrimerTurnedParam = "turned"
	studyPrimerFrontValue  = "0"
	studyPrimerTurnedValue = "1"
)

// studyPreScreenedParam names the card whose Already-known Undo the page offers.
const studyPreScreenedParam = "pre_screened"

// primerUndoStore is what the Undo offer and the Undo write read and change: the
// card while its Already-known answer is undoable, and clearing that answer.
type primerUndoStore interface {
	StudyPrimerCardUndoable(ctx context.Context, owner, language, cardID string) (domain.StudyPrimerCard, bool, error)
	ClearStudyPrimerCardFirstAnswer(ctx context.Context, owner, language, cardID string, now time.Time) error
}

// studyPreScreenedView is the Undo offer of an Already-known answer, shown above
// the next card and on the session's completion screen (ADR 0190 §5).
type studyPreScreenedView struct {
	CardID, Name string
}

// studyPrimerTurned is the hidden field value a rendered card carries.
func studyPrimerTurned(showAnswer bool) string {
	if showAnswer {
		return studyPrimerTurnedValue
	}
	return studyPrimerFrontValue
}

// loadPreScreenedUndo reads the card whose Already-known Undo the page was asked
// to offer. The offer belongs to the Priming session the page shows: it offers
// nothing unless the page names a session, the card is in that session, the card
// is the learner's, in this language, still answered Already known and not
// completed.
func (h *Handler) loadPreScreenedUndo(r *http.Request, store primerUndoStore, owner string, view *studyPageView) error {
	cardID := strings.TrimSpace(r.URL.Query().Get(studyPreScreenedParam))
	if cardID == "" {
		return nil
	}
	card, undoable, err := store.StudyPrimerCardUndoable(r.Context(), owner, view.Language, cardID)
	if err != nil {
		return err
	}
	if !undoable {
		return nil
	}
	if view.PrimerSessionID == "" || card.BatchID != view.PrimerSessionID {
		return nil
	}
	headword, partOfSpeech := studyDiscardName(view.Language, card.StudyItem)
	view.PreScreened = &studyPreScreenedView{CardID: card.ID, Name: headword + " (" + partOfSpeech + ")"}
	return nil
}

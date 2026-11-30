package webapp

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
)

// studyDiscardLabel is the label of the Discard control of a word's card, an
// introduction or a review: it names the word and its part of speech and says
// the discard is everywhere, in every Book. It is empty for a card that does
// not offer Discard.
func studyDiscardLabel(language string, progress domain.StudyProgress) string {
	if progress.IsIdiom() || progress.Held {
		return ""
	}
	return "Discard " + lemmadisplay.Format(language, progress.CanonicalLemma, progress.UPOS) + " (" + concordancePartOfSpeechName(progress.UPOS) + ") everywhere"
}

// discardStudyCard records the learner's discard of the word whose card, an
// introduction or a review, they were shown (ADR 0146). The discard is an
// answer, never a grade: no review-log row or schedule change is written. A new
// word leaves its batch without being replaced; a word with graded reviews
// keeps its progress and is held. Study never offers it again. Like a grade,
// a discard of a card that is no longer the one due is ignored, and a repeat of
// a discard is the discard, so a double tap changes nothing more (the store
// compares the card's material and reps under the word's lock).
func (h *Handler) discardStudyCard(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	reps, repsErr := strconv.ParseInt(r.FormValue("reps"), 10, 64)
	progressID := strings.TrimSpace(r.FormValue("progress"))
	if repsErr != nil || reps < 0 || progressID == "" {
		http.Error(w, "invalid discard", http.StatusBadRequest)
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	state, err := h.studyCardState(r, owner, language, progressID, now)
	if err != nil {
		fail(w, err)
		return
	}
	if state == studyCardNotDue {
		redirect(w, r, back)
		return
	}
	if state == studyCardDue {
		// Discard is offered on a word's card only; an Idiom is not discarded by
		// a request that was never offered.
		offered, err := h.studyDiscardOffered(r, owner, language, progressID)
		if err != nil {
			fail(w, err)
			return
		}
		if !offered {
			redirect(w, r, back)
			return
		}
	}
	discard, err := store.DiscardStudyItem(r.Context(), owner, domain.StudyDiscardRecord{
		ProgressID: progressID, MaterialID: strings.TrimSpace(r.FormValue("material")), ExpectedReps: reps, DiscardedAt: now,
	})
	switch {
	case err == nil:
		redirectAfterDiscard(w, r, back, discard)
	case errors.Is(err, domain.ErrNotFound) && state == studyCardUnknown:
		http.NotFound(w, r)
	case errors.Is(err, domain.ErrStudyStale) || errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// studyDiscardOffered reports whether the word's card offers Discard.
func (h *Handler) studyDiscardOffered(r *http.Request, owner, language, progressID string) (bool, error) {
	progress, err := h.services.Store.Study.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		return false, err
	}
	for _, item := range progress {
		if item.ID == progressID {
			return studyDiscardLabel(language, item) != "", nil
		}
	}
	return false, nil
}

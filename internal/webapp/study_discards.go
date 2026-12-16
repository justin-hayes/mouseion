package webapp

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
)

// studyDiscardLabel is the label of the Discard control of a word's or Idiom's
// card, an introduction or a review: it names the item and its part of speech
// (an Idiom is named by its headword and "idiom") and says the discard is
// everywhere, in every Book. It is empty for a card that does not offer
// Discard.
func studyDiscardLabel(language string, progress domain.StudyProgress) string {
	if progress.Held {
		return ""
	}
	headword, partOfSpeech := studyDiscardName(language, progress.StudyItem)
	return studyDiscardActionLabel(headword, partOfSpeech)
}

// studyDiscardActionLabel names a Discard control for an item with the given
// headword and part of speech: "Discard <word> (<part of speech>) everywhere",
// the same wording on a recognition card and a Primer card.
func studyDiscardActionLabel(headword, partOfSpeech string) string {
	return "Discard " + headword + " (" + partOfSpeech + ") everywhere"
}

// studyDiscardName is the headword and the part of speech a discard of the item
// is named by: a word's lemma and part of speech, an Idiom's headword and
// "idiom".
func studyDiscardName(language string, item domain.StudyItem) (headword, partOfSpeech string) {
	if item.IsIdiom() {
		return item.CanonicalLemma, "idiom"
	}
	return lemmadisplay.Format(language, item.CanonicalLemma, item.UPOS), concordancePartOfSpeechName(item.UPOS)
}

// discardStudyCard records the learner's discard of the word whose card, an
// introduction or a review, they were shown (ADR 0146). The discard is an
// answer, never a grade: no review-log row or schedule change is written. A new
// word leaves its batch without being replaced; a word with graded reviews
// keeps its progress and is held. Study never offers it again. Like a grade,
// a discard of a card that is no longer the one due is ignored, and a repeat of
// a discard is the discard, so a double tap changes nothing more (the store
// compares the card's material and reps under the word's lock).
//
//nolint:gocognit,nestif // the shared discard route validates a card, plan entry and offered control.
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
	current, state, err := h.studyCardState(r, store, owner, language, progressID, now)
	if err != nil {
		fail(w, err)
		return
	}
	if state == studyCardNotDue {
		redirect(w, r, back)
		return
	}
	if state == studyCardDue {
		_, ok, err := h.studyPlanAnswerTarget(r.Context(), owner, language, current, r.Form, now)
		if err != nil {
			fail(w, err)
			return
		}
		if !ok {
			redirect(w, r, back)
			return
		}
		// A request for a card that never offered Discard (a held item's) is
		// not a discard.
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

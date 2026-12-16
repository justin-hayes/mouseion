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

// The source of a Discard form: a recognition card or a Production card, so the
// shared discard route validates the card the form came from.
const (
	studyDiscardSourceRecognition = "recognition"
	studyDiscardSourceProduction  = "production"
)

// studyDiscardFormFields are the shared fields of a card Discard form: the
// word's Study progress ID, its material ID and the Study rep count shown.
type studyDiscardFormFields struct {
	ProgressID, MaterialID string
	Reps                   int64
}

// parseStudyDiscardFormFields reads the shared fields a card's Discard form
// posts. ok is false for a malformed rep count or a missing progress ID; each
// branch applies its own rep floor and material requirement.
func parseStudyDiscardFormFields(r *http.Request) (studyDiscardFormFields, bool) {
	reps, err := strconv.ParseInt(r.FormValue("reps"), 10, 64)
	fields := studyDiscardFormFields{
		ProgressID: strings.TrimSpace(r.FormValue("progress")),
		MaterialID: strings.TrimSpace(r.FormValue("material")),
		Reps:       reps,
	}
	return fields, err == nil && fields.ProgressID != ""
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
	source := strings.TrimSpace(r.FormValue("source"))
	switch source {
	case studyDiscardSourceProduction:
		h.discardStudyProductionCard(w, r, language, back)
		return
	case "", studyDiscardSourceRecognition:
	default:
		http.Error(w, "invalid discard", http.StatusBadRequest)
		return
	}
	fields, fieldsOK := parseStudyDiscardFormFields(r)
	if !fieldsOK || fields.Reps < 0 {
		http.Error(w, "invalid discard", http.StatusBadRequest)
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	current, state, err := h.studyCardState(r, store, owner, language, fields.ProgressID, now)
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
		offered, err := h.studyDiscardOffered(r, owner, language, fields.ProgressID)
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
		ProgressID: fields.ProgressID, MaterialID: fields.MaterialID, ExpectedReps: fields.Reps, DiscardedAt: now,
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

// discardStudyProductionCard records the learner's Discard of the word whose
// Production card they were shown (ADR 0146, ADR 0166 §3). It is the same
// discard by vocabulary identity as a recognition card's, validated against the
// Production card's Study progress, material, Production eligibility and active
// Production plan entry instead of a due recognition card. A stale, unknown or
// no-longer-offered form returns to Today without writing.
func (h *Handler) discardStudyProductionCard(w http.ResponseWriter, r *http.Request, language, back string) {
	fields, fieldsOK := parseStudyDiscardFormFields(r)
	planKind := domain.StudyDayPlanItemKind(strings.TrimSpace(r.FormValue("plan_kind")))
	// A Production word is Mature with Study reps, and the store treats an
	// empty material as a wildcard; both must be present on its discard.
	if !fieldsOK || fields.Reps <= 0 || fields.MaterialID == "" {
		http.Error(w, "invalid discard", http.StatusBadRequest)
		return
	}
	if planKind != domain.StudyDayPlanProductionReview && planKind != domain.StudyDayPlanFirstProduction {
		redirect(w, r, back)
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	current, err := h.loadStudyProgressByID(r, store, owner, language, fields.ProgressID)
	if err != nil {
		fail(w, err)
		return
	}
	if current == nil || current.Memory.Reps != fields.Reps || current.MaterialID != fields.MaterialID || studyDiscardLabel(language, *current) == "" {
		redirect(w, r, back)
		return
	}
	eligible, err := h.studyProductionEligibility(r.Context(), store, owner, language, current.StudyItem)
	if err != nil {
		fail(w, err)
		return
	}
	if !domain.StudyProductionEligible(*current, eligible) {
		redirect(w, r, back)
		return
	}
	plan, err := store.GetStudyDayPlan(r.Context(), owner, language, domain.StudyDay(now))
	if errors.Is(err, domain.ErrNotFound) {
		redirect(w, r, back)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	if _, found := activeStudyDayPlanProduction(plan, *current, planKind); !found {
		redirect(w, r, back)
		return
	}
	discard, err := store.DiscardStudyItem(r.Context(), owner, domain.StudyDiscardRecord{
		ProgressID: fields.ProgressID, MaterialID: fields.MaterialID, ExpectedReps: fields.Reps, DiscardedAt: now,
	})
	switch {
	case err == nil:
		redirectAfterDiscard(w, r, back, discard)
	case errors.Is(err, domain.ErrStudyStale) || errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// studyDiscardOffered reports whether the word's card offers Discard.
func (h *Handler) studyDiscardOffered(r *http.Request, owner, language, progressID string) (bool, error) {
	current, err := h.loadStudyProgressByID(r, h.services.Store.Study, owner, language, progressID)
	if err != nil {
		return false, err
	}
	return current != nil && studyDiscardLabel(language, *current) != "", nil
}

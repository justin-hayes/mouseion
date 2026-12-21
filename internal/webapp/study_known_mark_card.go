package webapp

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
)

// studyMarkKnownLabel is the label of the Mark as known control of a word's
// card, an introduction or a review: "Mark <headword> (<part of speech>) as
// known everywhere". It is empty for a card that does not offer it: a held
// word or an Idiom (ADR 0206 §10).
func studyMarkKnownLabel(language string, progress domain.StudyProgress) string {
	if progress.Held || progress.IsIdiom() {
		return ""
	}
	headword, partOfSpeech := studyDiscardName(language, progress.StudyItem)
	return "Mark " + headword + " (" + partOfSpeech + ") as known everywhere"
}

// studyMarkKnownParts are the headword and part of speech the Mark as known
// control names; both are empty where it is not offered.
func studyMarkKnownParts(language string, progress domain.StudyProgress) (headword, partOfSpeech string) {
	if studyMarkKnownLabel(language, progress) == "" {
		return "", ""
	}
	return studyDiscardName(language, progress.StudyItem)
}

// markStudyCardKnown records the learner's Mark as known of the word whose
// card, an introduction or a review, they were shown (ADR 0206 §10). The
// fields and checks copy Discard: the card must be the one shown and offered;
// a card not due, not offered, held or not the one shown is ignored as Discard
// ignores it. A card that is the word's introduction leaves today's plan and
// has its never-graded progress removed and saved for Undo; a review keeps its
// Study progress and is held. After the mark Today redirects with the batch
// whose Undo the next card offers.
//
//nolint:gocognit,nestif // the shared card route validates a card, plan entry and offered control.
func (h *Handler) markStudyCardKnown(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	source := strings.TrimSpace(r.FormValue("source"))
	switch source {
	case studyDiscardSourceProduction:
		h.markStudyProductionCardKnown(w, r, language, back)
		return
	case "", studyDiscardSourceRecognition:
	default:
		http.Error(w, "invalid mark", http.StatusBadRequest)
		return
	}
	fields, fieldsOK := parseStudyDiscardFormFields(r)
	if !fieldsOK || fields.Reps < 0 {
		http.Error(w, "invalid mark", http.StatusBadRequest)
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
		offered, err := h.studyKnownMarkOffered(r, owner, language, fields.ProgressID)
		if err != nil {
			fail(w, err)
			return
		}
		if !offered {
			redirect(w, r, back)
			return
		}
	}
	batch, err := store.MarkStudyCardKnown(r.Context(), owner, domain.StudyKnownMarkRecord{
		ProgressID: fields.ProgressID, MaterialID: fields.MaterialID, ExpectedReps: fields.Reps, MarkedAt: now,
	})
	switch {
	case err == nil && batch.ID != "":
		redirectAfterKnownCardMark(w, r, back, batch.ID)
	case err == nil:
		redirect(w, r, back)
	case errors.Is(err, domain.ErrNotFound) && state == studyCardUnknown:
		http.NotFound(w, r)
	case errors.Is(err, domain.ErrStudyStale) || errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// markStudyProductionCardKnown records the learner's Mark as known of the word
// whose Production card they were shown (ADR 0206 §10). It is the same mark by
// vocabulary identity as a recognition card's, validated against the
// Production card's Study progress, material, Production eligibility and active
// Production plan entry instead of a due recognition card, as Discard is. A
// stale, unknown or no-longer-offered form returns to Today without writing.
func (h *Handler) markStudyProductionCardKnown(w http.ResponseWriter, r *http.Request, language, back string) {
	fields, fieldsOK := parseStudyDiscardFormFields(r)
	planKind := domain.StudyDayPlanItemKind(strings.TrimSpace(r.FormValue("plan_kind")))
	// A Production word is Mature with Study reps, and the store treats an
	// empty material as a wildcard; both must be present on its mark.
	if !fieldsOK || fields.Reps <= 0 || fields.MaterialID == "" {
		http.Error(w, "invalid mark", http.StatusBadRequest)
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
	if current == nil || current.Memory.Reps != fields.Reps || current.MaterialID != fields.MaterialID || studyMarkKnownLabel(language, *current) == "" {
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
	batch, err := store.MarkStudyCardKnown(r.Context(), owner, domain.StudyKnownMarkRecord{
		ProgressID: fields.ProgressID, MaterialID: fields.MaterialID, ExpectedReps: fields.Reps, MarkedAt: now,
	})
	switch {
	case err == nil && batch.ID != "":
		redirectAfterKnownCardMark(w, r, back, batch.ID)
	case err == nil:
		redirect(w, r, back)
	case errors.Is(err, domain.ErrStudyStale) || errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// studyKnownMarkOffered reports whether the word's card offers Mark as known:
// the word is unheld, not an Idiom, and in this language.
func (h *Handler) studyKnownMarkOffered(r *http.Request, owner, language, progressID string) (bool, error) {
	current, err := h.loadStudyProgressByID(r, h.services.Store.Study, owner, language, progressID)
	if err != nil {
		return false, err
	}
	return current != nil && studyMarkKnownLabel(language, *current) != "", nil
}

// redirectAfterKnownCardMark sends the learner to the next card with the batch
// whose Undo the card offers.
func redirectAfterKnownCardMark(w http.ResponseWriter, r *http.Request, back, batchID string) {
	redirect(w, r, studyBackWith(back, url.Values{knownBatchParam: {batchID}}.Encode()))
}

// studyKnownMarkView is the Undo offer of a Mark as known, shown above the next
// card (ADR 0206 §10): the batch and the headword it names.
type studyKnownMarkView struct {
	BatchID, Name string
}

// loadKnownCardMarkOffer reads the mark batch the Study page was asked to
// offer Undo of. It is nothing unless the batch is the learner's, in this
// language, a mark, and no other Study action followed it (ADR 0206 §8).
func (h *Handler) loadKnownCardMarkOffer(r *http.Request, owner string, view *studyPageView) error {
	id := strings.TrimSpace(r.URL.Query().Get(knownBatchParam))
	if id == "" {
		return nil
	}
	batch, undoable, err := h.services.Store.Study.StudyKnownMarkBatchUndoable(r.Context(), owner, id)
	if err != nil {
		return err
	}
	if !undoable || batch.ID == "" || batch.Language != view.Language || batch.Action != domain.StudyKnownMarkActionMark {
		return nil
	}
	var name string
	switch {
	case len(batch.Items) == 1:
		name = lemmadisplay.Format(view.Language, batch.Items[0].CanonicalLemma, batch.Items[0].UPOS)
	case batch.Count > 1:
		name = fmt.Sprintf("%d words", batch.Count)
	default:
		return nil
	}
	view.KnownMark = &studyKnownMarkView{BatchID: batch.ID, Name: name}
	return nil
}

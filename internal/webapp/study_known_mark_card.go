package webapp

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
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
// card, an introduction or a review, they were shown (ADR 0206 §10). The form
// is bound to the card shown before anything is written: a card the learner
// has no progress for in this language is not found; a card not due, not the
// one shown (its plan entry is not active and shown today), not offering the
// control, answered or replaced since is ignored and returns to Today. A card
// that is the word's introduction leaves today's plan and has its never-graded
// progress removed and saved for Undo; a review keeps its Study progress and
// is held. After the mark Today redirects with the batch whose Undo the next
// card offers.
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
	switch state {
	case studyCardUnknown:
		http.NotFound(w, r)
		return
	case studyCardNotDue:
		redirect(w, r, back)
		return
	case studyCardDue:
	}
	shown, err := h.studyKnownMarkCardShown(r, owner, language, current, fields)
	if err != nil {
		fail(w, err)
		return
	}
	if !shown {
		redirect(w, r, back)
		return
	}
	h.storeStudyCardKnownMark(w, r, back, domain.StudyKnownMarkRecord{
		ProgressID: fields.ProgressID, Language: language, MaterialID: fields.MaterialID, ExpectedReps: fields.Reps, MarkedAt: now,
	})
}

// studyKnownMarkCardShown reports whether the recognition card a Mark as
// known names is the one Today showed and offers the control: the card's plan
// entry is active and was shown today, the form's material and Study reps are
// the card's, and the word is unheld and not an Idiom.
func (h *Handler) studyKnownMarkCardShown(r *http.Request, owner, language string, current domain.StudyProgress, fields studyDiscardFormFields) (bool, error) {
	if current.Memory.Reps != fields.Reps || (fields.MaterialID != "" && current.MaterialID != fields.MaterialID) || studyMarkKnownLabel(language, current) == "" {
		return false, nil
	}
	target, ok, err := h.studyPlanAnswerTarget(r.Context(), owner, language, current, r.Form, h.now())
	if err != nil || !ok {
		return false, err
	}
	return target.isPlan && !target.entry.ShownAt.IsZero(), nil
}

// storeStudyCardKnownMark writes a validated card's Mark as known and answers
// it: the next card with the batch's Undo, or Today when the store found the
// word held, answered or replaced since.
func (h *Handler) storeStudyCardKnownMark(w http.ResponseWriter, r *http.Request, back string, record domain.StudyKnownMarkRecord) {
	batch, err := h.services.Store.Study.MarkStudyCardKnown(r.Context(), user(r).ID, record)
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

// markStudyProductionCardKnown records the learner's Mark as known of the word
// whose Production card they were shown (ADR 0206 §10). It is the same mark by
// vocabulary identity as a recognition card's, bound to the Production card
// shown instead of a due recognition card: the Production card's Study
// progress, Study and Production rep counts and material, its Production
// eligibility, and its active Production plan entry, shown today. A stale,
// unknown, unshown or no-longer-offered form returns to Today without writing.
func (h *Handler) markStudyProductionCardKnown(w http.ResponseWriter, r *http.Request, language, back string) {
	fields, fieldsOK := parseStudyDiscardFormFields(r)
	planKind := domain.StudyDayPlanItemKind(strings.TrimSpace(r.FormValue("plan_kind")))
	productionReps, productionRepsErr := strconv.ParseInt(r.FormValue("production_reps"), 10, 64)
	// A Production word is Mature with Study reps, and the store treats an
	// empty material as a wildcard; both must be present on its mark, with
	// the Production rep count the card showed.
	if !fieldsOK || fields.Reps <= 0 || fields.MaterialID == "" || productionRepsErr != nil || productionReps < 0 {
		http.Error(w, "invalid mark", http.StatusBadRequest)
		return
	}
	if planKind != domain.StudyDayPlanProductionReview && planKind != domain.StudyDayPlanFirstProduction {
		redirect(w, r, back)
		return
	}
	owner, now := user(r).ID, h.now()
	shown, err := h.studyProductionKnownMarkCardShown(r, owner, language, fields, planKind, productionReps)
	if err != nil {
		fail(w, err)
		return
	}
	if !shown {
		redirect(w, r, back)
		return
	}
	h.storeStudyCardKnownMark(w, r, back, domain.StudyKnownMarkRecord{
		ProgressID: fields.ProgressID, Language: language, MaterialID: fields.MaterialID, ExpectedReps: fields.Reps, MarkedAt: now,
	})
}

// studyProductionKnownMarkCardShown reports whether the Production card a Mark
// as known names is the one Today showed: the word's progress, Study reps and
// material match, it offers the control and is Production eligible, its
// Production rep count is the one the card showed, and its active plan entry of
// the kind was shown today.
func (h *Handler) studyProductionKnownMarkCardShown(r *http.Request, owner, language string, fields studyDiscardFormFields, planKind domain.StudyDayPlanItemKind, productionReps int64) (bool, error) {
	store, now := h.services.Store.Study, h.now()
	current, err := h.loadStudyProgressByID(r, store, owner, language, fields.ProgressID)
	if err != nil {
		return false, err
	}
	if current == nil || current.Memory.Reps != fields.Reps || current.MaterialID != fields.MaterialID || studyMarkKnownLabel(language, *current) == "" {
		return false, nil
	}
	eligible, err := h.studyProductionEligibility(r.Context(), store, owner, language, current.StudyItem)
	if err != nil || !domain.StudyProductionEligible(*current, eligible) {
		return false, err
	}
	production, err := store.ListStudyProduction(r.Context(), owner, language)
	if err != nil {
		return false, err
	}
	shownReps := int64(0)
	for _, progress := range production {
		if progress.ProgressID == current.ID {
			shownReps = progress.Memory.Reps
		}
	}
	if shownReps != productionReps {
		return false, nil
	}
	plan, err := store.GetStudyDayPlan(r.Context(), owner, language, domain.StudyDay(now))
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	entry, found := activeStudyDayPlanProduction(plan, *current, planKind)
	return found && !entry.ShownAt.IsZero(), nil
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

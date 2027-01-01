package webapp

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/justin-hayes/mouseion/internal/studyrules"
)

// studyDiscardLabel is the label of the Discard control of a word's or Idiom's
// card, an introduction or a review: it names the item and its part of speech
// (an Idiom is named by its headword and "idiom") and says the discard is
// everywhere, in every Book. It is empty for a card that does not offer
// Discard: an item held by an open Wrong-word report or a Discard. A word
// held only by a Marked known claim keeps Discard and Report on its Production
// card (ADR 0207 §§1, 3).
func studyDiscardLabel(language string, progress domain.StudyProgress) string {
	if !domain.StudyCardOffersDiscard(progress) {
		return ""
	}
	headword, partOfSpeech := studyDiscardName(language, progress.StudyItem)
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

// parseStudyProductionDiscardReps reads the Production rep count a Production
// Discard form carries, as the Production report form does: a malformed or
// negative count is invalid. A form without the field is a page from before
// the count existed, reported as missing so its count is not checked.
func parseStudyProductionDiscardReps(r *http.Request) (reps int64, missing, ok bool) {
	raw := r.FormValue("production_reps")
	if _, present := r.Form["production_reps"]; !present {
		return 0, true, true
	}
	reps, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || reps < 0 {
		return 0, false, false
	}
	return reps, false, true
}

// studyDayCarried reports whether the form named the Study day field at all.
func studyDayCarried(r *http.Request) bool {
	_, present := r.Form["study_day"]
	return present
}

// studyStandingDiscardStore is what finding a standing Discard for an unknown
// recognition card reads: the language's Discards and the material the posted
// form named, whose word identity names the Discard after a material refresh.
type studyStandingDiscardStore interface {
	ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error)
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
}

// discardStudyCard records the learner's discard of the word whose card, an
// introduction or a review, they were shown (ADR 0146). The discard is an
// answer, never a grade: no review-log row or schedule change is written. A new
// word leaves its batch without being replaced; a word with graded reviews
// keeps its progress and is held. Study never offers it again. Like a grade,
// a discard of a card that is no longer the one due is ignored, and a repeat of
// a discard is the discard, so a double tap changes nothing more (the store
// compares the card's material and reps under the word's lock). An unknown card
// is a 404 unless a standing Discard of the word its posted material names
// answers the repeat; the store is never asked to discard an unknown card.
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
	decision, err := studyrules.AdmitCard(r.Context(), store, h.ensureStudyDayPlan, studyrules.CardInput{
		OwnerID: owner, Language: language, Now: now,
		Action: studyrules.CardActionDiscard, CardType: domain.StudyCardRecognition,
		ProgressID: fields.ProgressID, StudyReps: fields.Reps, MaterialID: fields.MaterialID,
		PlanKind:      domain.StudyDayPlanItemKind(strings.TrimSpace(r.FormValue("plan_kind"))),
		StudyDayShown: studyDayShown(r),
	})
	if err != nil {
		fail(w, err)
		return
	}
	if decision.Outcome == studyrules.CardUnknown {
		discard, found, err := h.lookUpUnknownStudyDiscard(r.Context(), store, owner, language, fields.MaterialID)
		if err != nil {
			fail(w, err)
			return
		}
		if !found {
			http.NotFound(w, r)
			return
		}
		redirectAfterDiscard(w, r, back, discard)
		return
	}
	if decision.Outcome == studyrules.CardStale {
		if err := h.lookUpRepeatedStudyDiscard(r.Context(), store, owner, language, fields.MaterialID, decision.Progress); err != nil {
			fail(w, err)
			return
		}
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

// lookUpUnknownStudyDiscard finds the standing Discard that answers the repeat
// of an unknown recognition card: a Discard (never a Marked known row) of the
// word the posted material names, matched by the material the Discard removed
// or by that material's word identity, since a Discard made after a refresh
// stores the refreshed material. An empty material finds none and a failed read
// is returned.
func (h *Handler) lookUpUnknownStudyDiscard(ctx context.Context, store studyStandingDiscardStore, owner, language, materialID string) (domain.StudyDiscard, bool, error) {
	if materialID == "" {
		return domain.StudyDiscard{}, false, nil
	}
	discards, err := store.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return domain.StudyDiscard{}, false, err
	}
	if discard, found := standingStudyDiscard(discards, func(d domain.StudyDiscard) bool { return d.MaterialID == materialID }); found {
		return discard, true, nil
	}
	material, err := store.GetStudyMaterial(ctx, owner, materialID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.StudyDiscard{}, false, nil
	}
	if err != nil {
		return domain.StudyDiscard{}, false, err
	}
	discard, found := standingStudyDiscard(discards, func(d domain.StudyDiscard) bool { return d.StudyItem == material.StudyItem })
	return discard, found, nil
}

// standingStudyDiscard finds a Discard row matching match, skipping Marked
// known rows: only a Discard answers a repeated Discard.
func standingStudyDiscard(discards []domain.StudyDiscard, match func(domain.StudyDiscard) bool) (domain.StudyDiscard, bool) {
	for _, discard := range discards {
		if discard.Disposition != "" && discard.Disposition != domain.StudyDiscardDiscarded {
			continue
		}
		if match(discard) {
			return discard, true
		}
	}
	return domain.StudyDiscard{}, false
}

// discardStudyProductionCard records the learner's Discard of the word whose
// Production card they were shown (ADR 0146, ADR 0166 §3). It is the same
// discard by vocabulary identity as a recognition card's, validated against the
// Production card's Study progress, material, Production eligibility and active
// Production plan entry instead of a due recognition card. A stale or
// no-longer-offered form returns to Today without writing; an unknown card is a
// 404 and never reaches the store (a Production word has graded reviews, so its
// Discard never removes progress and a repeat is never unknown). A form
// carrying a Study day must carry its Production rep count too; a form with
// neither is a page from before the count existed, unchecked and same-day.
func (h *Handler) discardStudyProductionCard(w http.ResponseWriter, r *http.Request, language, back string) {
	fields, fieldsOK := parseStudyDiscardFormFields(r)
	productionReps, productionRepsMissing, productionRepsOK := parseStudyProductionDiscardReps(r)
	planKind := domain.StudyDayPlanItemKind(strings.TrimSpace(r.FormValue("plan_kind")))
	// A Production word is Mature with Study reps, and the store treats an
	// empty material as a wildcard; both must be present on its discard.
	if !fieldsOK || fields.Reps <= 0 || fields.MaterialID == "" || !productionRepsOK ||
		(productionRepsMissing && studyDayCarried(r)) {
		http.Error(w, "invalid discard", http.StatusBadRequest)
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	decision, err := studyrules.AdmitCard(r.Context(), store, h.ensureStudyDayPlan, studyrules.CardInput{
		OwnerID: owner, Language: language, Now: now,
		Action: studyrules.CardActionDiscard, CardType: domain.StudyCardProduction,
		ProgressID: fields.ProgressID, StudyReps: fields.Reps,
		ProductionReps: productionReps, ProductionRepsMissing: productionRepsMissing,
		MaterialID: fields.MaterialID,
		PlanKind:   planKind, StudyDayShown: studyDayShown(r),
	})
	if err != nil {
		fail(w, err)
		return
	}
	if decision.Outcome == studyrules.CardUnknown {
		http.NotFound(w, r)
		return
	}
	if decision.Outcome == studyrules.CardStale {
		if planKind == domain.StudyDayPlanProductionReview || planKind == domain.StudyDayPlanFirstProduction {
			if err := h.lookUpRepeatedStudyDiscard(r.Context(), store, owner, language, fields.MaterialID, decision.Progress); err != nil {
				fail(w, err)
				return
			}
		}
		redirect(w, r, back)
		return
	}
	var expectedProductionReps *int64
	if !productionRepsMissing {
		expectedProductionReps = &productionReps
	}
	discard, err := store.DiscardStudyItem(r.Context(), owner, domain.StudyDiscardRecord{
		ProgressID: fields.ProgressID, MaterialID: fields.MaterialID, ExpectedReps: fields.Reps,
		ExpectedProductionReps: expectedProductionReps, DiscardedAt: now,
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

// lookUpRepeatedStudyDiscard reads the language's discards looking for a
// standing Discard of the card's material or word before a stale card answers
// (spec #4482: a repeat is looked for before a card is refused).
// This spec keeps each path's baseline response, so the match does not change
// that answer; a failed read is returned.
func (h *Handler) lookUpRepeatedStudyDiscard(ctx context.Context, store studyDiscardListStore, owner, language, materialID string, progress domain.StudyProgress) error {
	discards, err := store.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return err
	}
	for _, discard := range discards {
		if discard.Disposition == domain.StudyDiscardMarkedKnown {
			continue
		}
		if materialID != "" && discard.MaterialID == materialID {
			return nil
		}
		if progress.ID != "" && discard.StudyItem == progress.StudyItem {
			return nil
		}
	}
	return nil
}

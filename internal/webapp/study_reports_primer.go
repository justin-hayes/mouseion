package webapp

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyPrimerWrongWordQuestion is the Primer Wrong-word question: the card has
// no highlighted sentence word, so it names the card's headword.
func studyPrimerWrongWordQuestion(headword string) string {
	headword = strings.TrimSpace(headword)
	if headword == "" {
		return "The word isn't the word this sentence uses"
	}
	return "The word isn't " + headword
}

// The Primer report consequences explain that the report is about the unseen
// source sentence and separate a wrong identity from a wrong Gloss on the
// right word.
const (
	studyPrimerWrongWordConsequence  = "Wrong word: the word is a different word from the one in its unseen source sentence, so the Gloss does not fit. The word is held and gets no reviews until you repair the occurrence."
	studyPrimerUnsuitableQuestion    = "The sentence isn't good for learning this word"
	studyPrimerUnsuitableConsequence = "Unsuitable context: the word is right, but its unseen source sentence does not teach its own meaning, for example inside an Idiom, or the Gloss does not fit the word. The sentence is never used for this word again, and the word is prepared again before it is shown or introduced."
)

// studyPrimerReportedView is a Primer card's Unsuitable-context report shown
// once more with Undo and Next. It carries no sentence, translation or source
// Book: the unseen sentence is never revealed (ADR 0178 §5-§6).
type studyPrimerReportedView struct {
	ReportID, CardID string
}

// reportStudyChecklistComingUpCard records the learner's report of a revealed
// Primer card in a Coming-up session's card step: Wrong word holds the word
// and Unsuitable context retires the card's material sentence, so in either
// case the card leaves the session and its "N of M" count. The report is on
// the card's stored material (never a posted one). An exact repeat of an open
// report returns it even though its card has left the cohort; another open
// report on the word or material is a conflict that changes nothing.
//
//nolint:gocognit // the shared Primer report route validates the session, card, repeat and revealed scope together.
func (h *Handler) reportStudyChecklistComingUpCard(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	kind, kindOK := domain.ParseStudyReportKind(r.FormValue("kind"))
	note, noteOK := domain.CleanStudyReportNote(r.FormValue("note"))
	sessionID := strings.TrimSpace(r.FormValue(studyPrimerSessionParam))
	cardID := strings.TrimSpace(r.FormValue("card"))
	if !kindOK || !noteOK || sessionID == "" || cardID == "" {
		renderStatus(w, r, http.StatusBadRequest, StudyReportInvalidPage(user(r), h.csrf(w, r), language))
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	batch, err := store.StudyPrimerSession(r.Context(), owner, language, sessionID)
	if errors.Is(err, domain.ErrNotFound) {
		redirect(w, r, studyChecklistComingUpPath(language))
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	back := studyChecklistComingUpSessionPath(language, batch.ID)
	cards, err := store.StudyPrimerSessionCards(r.Context(), owner, language, batch.ID)
	if err != nil {
		fail(w, err)
		return
	}
	card, found := studyPrimerSessionCard(cards, cardID)
	if !found || card.MaterialID == "" {
		redirect(w, r, back)
		return
	}
	material, err := store.GetStudyMaterial(r.Context(), owner, card.MaterialID)
	if errors.Is(err, domain.ErrNotFound) {
		redirect(w, r, back)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	existing, conflict, err := h.primerReportOpenReport(r.Context(), store, owner, language, card, material, kind)
	if err != nil {
		fail(w, err)
		return
	}
	if conflict {
		redirect(w, r, back)
		return
	}
	if existing != nil {
		redirect(w, r, studyBackAfterReport(back, *existing))
		return
	}
	if _, ok := h.guardStudyChecklistComingUpCard(store, w, r, language, sessionID, cardID); !ok {
		return
	}
	if card.RevealedAt.IsZero() || card.Complete() || card.FirstAnswer == domain.StudyPrimerAnswerAlreadyKnown || card.CheckedAt.IsZero() {
		redirect(w, r, back)
		return
	}
	report, err := store.CreateStudyReport(r.Context(), owner, domain.StudyReportRecord{
		ProgressID: "", MaterialID: card.MaterialID, Kind: kind, Note: note, CreatedAt: now, ContextKind: domain.ReviewContextIntroducing,
	})
	switch {
	case err == nil:
		redirect(w, r, studyBackAfterReport(back, report))
	case errors.Is(err, domain.ErrStudyStale) || errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// primerReportOpenReport finds the open report a Primer report would repeat or
// conflict with: a Wrong-word report of the word's identity, or an
// Unsuitable-context report of the card's material. An exact repeat returns
// the report; another cue is a conflict.
func (h *Handler) primerReportOpenReport(ctx context.Context, store StudyStore, owner, language string, card domain.StudyPrimerCard, material domain.StudyMaterial, kind domain.StudyReportKind) (*domain.StudyReport, bool, error) {
	if kind == domain.StudyReportWrongWord {
		reports, err := store.ListOpenStudyReports(ctx, owner, language, kind)
		if err != nil {
			return nil, false, err
		}
		for i := range reports {
			if reports[i].StudyItem != card.StudyItem {
				continue
			}
			if studyReportMatchesCue(reports[i], card.MaterialID, material.Source()) {
				return &reports[i], false, nil
			}
			return nil, true, nil
		}
		return nil, false, nil
	}
	report, err := store.GetOpenStudyReportOfMaterial(ctx, owner, card.MaterialID, kind)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if studyReportMatchesCue(report, card.MaterialID, material.Source()) {
		return &report, false, nil
	}
	return nil, true, nil
}

// studyPrimerSessionCard finds a session's card with the ID.
func studyPrimerSessionCard(cards []domain.StudyPrimerCard, cardID string) (domain.StudyPrimerCard, bool) {
	for _, card := range cards {
		if card.ID == cardID {
			return card, true
		}
	}
	return domain.StudyPrimerCard{}, false
}

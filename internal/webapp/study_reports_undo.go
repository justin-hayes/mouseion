package webapp

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// undoStudyReport undoes the learner's Unsuitable-context report while its card
// is shown (ADR 0135 §3). The store refuses once another Study action followed
// or the learner moved on; like a stale grade, that and a report already ended
// change nothing and the learner is sent back to Study. An undone report returns
// the word's card, with its answer side shown as it was reported. A Primer
// session's form is scoped to the session and card whose material the report
// named, and returns to the session path.
func (h *Handler) undoStudyReport(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	owner, store := user(r).ID, h.services.Store.Study
	back, scoped, ok := h.scopedStudyReportBack(w, r, owner, language, back)
	if !ok {
		return
	}
	report, ok := h.ownedStudyReport(w, r, language)
	if !ok {
		return
	}
	if !h.requireStudyReportScope(w, r, store, owner, language, back, scoped, report) {
		return
	}
	err := store.UndoStudyReport(r.Context(), owner, report.ID, h.now())
	switch {
	case err == nil:
		if scoped {
			redirect(w, r, back)
			return
		}
		redirect(w, r, studyBackWith(back, "answer=1"))
	case errors.Is(err, domain.ErrStudyStale) || errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// nextAfterStudyReport moves the learner on from the reported card: the Undo
// offer ends and the report retires its sentence for good (ADR 0135 §3). A
// Primer session's form is scoped to the session and card whose material the
// report named, and returns to the session path, which ends a finished session
// on the overview. Otherwise a Next that finished today's plan lands on the
// overview with today's completion message (ADR 0195 §1).
func (h *Handler) nextAfterStudyReport(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	owner, store := user(r).ID, h.services.Store.Study
	back, scoped, ok := h.scopedStudyReportBack(w, r, owner, language, back)
	if !ok {
		return
	}
	report, ok := h.ownedStudyReport(w, r, language)
	if !ok {
		return
	}
	if report.Kind != domain.StudyReportUnsuitableContext {
		redirect(w, r, back)
		return
	}
	if !h.requireStudyReportScope(w, r, store, owner, language, back, scoped, report) {
		return
	}
	now := h.now()
	if err := store.EndStudyReport(r.Context(), owner, report.ID, domain.StudyReportEndRetired, now); err != nil && !errors.Is(err, domain.ErrNotFound) {
		fail(w, err)
		return
	}
	if scoped {
		redirect(w, r, back)
		return
	}
	h.redirectToStudyBackOrCompletion(w, r, store, owner, language, domain.StudyDay(now), back)
}

// scopedStudyReportBack reads the Primer session a report's Undo or Next form
// is scoped to. A form with no session keeps Today's return path; an invalid
// session refuses the action and sends the learner back to Today.
func (h *Handler) scopedStudyReportBack(w http.ResponseWriter, r *http.Request, owner, language, back string) (string, bool, bool) {
	sessionBack, scoped, sessionOK := h.studySessionFormBack(r.Context(), h.services.Store.Study, owner, language, r)
	if !scoped {
		return back, false, true
	}
	if !sessionOK {
		redirect(w, r, back)
		return "", true, false
	}
	return sessionBack, true, true
}

// requireStudyReportScope enforces a report form's Primer session and card
// scope: a Primer report (no Study progress row) must name its session and card
// and belong to that card, while a scoped form on any other report is refused.
// A Today report with no session keeps Today's return path. When the scope is
// refused it answers with a redirect and changes nothing.
func (h *Handler) requireStudyReportScope(w http.ResponseWriter, r *http.Request, store StudyStore, owner, language, back string, scoped bool, report domain.StudyReport) bool {
	if !scoped && report.ProgressID != "" {
		return true
	}
	if !h.reportBelongsToPrimerSessionCard(r.Context(), store, owner, language, r, report) {
		redirect(w, r, back)
		return false
	}
	return true
}

// reportBelongsToPrimerSessionCard reports whether a scoped Primer report form
// names a Primer Unsuitable-context report on the session card's material: no
// Study progress, the report's language, and the card in the session with the
// same stored material.
func (h *Handler) reportBelongsToPrimerSessionCard(ctx context.Context, store StudyStore, owner, language string, r *http.Request, report domain.StudyReport) bool {
	if report.ProgressID != "" || report.Language != language || report.MaterialID == "" {
		return false
	}
	sessionID := strings.TrimSpace(r.FormValue(studyPrimerSessionParam))
	cardID := strings.TrimSpace(r.FormValue("card"))
	if sessionID == "" || cardID == "" {
		return false
	}
	cards, err := store.StudyPrimerSessionCards(ctx, owner, language, sessionID)
	if err != nil {
		return false
	}
	for _, card := range cards {
		if card.ID == cardID {
			return card.MaterialID == report.MaterialID
		}
	}
	return false
}

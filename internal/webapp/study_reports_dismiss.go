package webapp

import (
	"errors"
	"log"
	"net/http"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// ownedStudyReport reads the report named by the request's path for a Study
// form. A report that is missing, of another learner or of another language is
// not found; the response is written and false returned.
func (h *Handler) ownedStudyReport(w http.ResponseWriter, r *http.Request, language string) (domain.StudyReport, bool) {
	report, err := h.services.Store.Study.GetStudyReport(r.Context(), user(r).ID, r.PathValue("id"))
	if errors.Is(err, domain.ErrNotFound) || (err == nil && report.Language != language) {
		http.NotFound(w, r)
		return domain.StudyReport{}, false
	}
	if err != nil {
		fail(w, err)
		return domain.StudyReport{}, false
	}
	return report, true
}

// dismissStudyReport ends a Wrong-word report the learner no longer wants held.
// The word's due time moves later by the time it was held, so nothing becomes
// overdue; no grade or review-log row is written and the material and Learned
// meaning stay as they are (ADR 0135 §2). A report that is gone, ended, of
// another learner or of another language is not found.
func (h *Handler) dismissStudyReport(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	report, ok := h.ownedStudyReport(w, r, language)
	if !ok {
		return
	}
	err := h.services.Store.Study.DismissStudyReport(r.Context(), user(r).ID, report.ID, h.now())
	if err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			fail(w, err)
			return
		}
		// Already ended (a second tap, or repaired meanwhile) leaves the list
		// current and carries no completion message.
		redirect(w, r, studyLanguagePath(pageKindStudyReports, language))
		return
	}
	h.redirectAfterEndingStudyReport(w, r, user(r).ID, language)
}

// redirectAfterEndingStudyReport sends a successful report dismissal or repair
// to Reported words, or to the Study overview with its completion message when
// no open Wrong-word report is left in the language (ADR 0195 §1). A failed
// open-report read falls back to Reported words without a completion message.
func (h *Handler) redirectAfterEndingStudyReport(w http.ResponseWriter, r *http.Request, owner, language string) {
	target := studyLanguagePath(pageKindStudyReports, language)
	reports, err := h.services.Store.Study.ListOpenStudyReports(r.Context(), owner, language, domain.StudyReportWrongWord)
	if err != nil {
		log.Printf("mouseion: count open Study reports after ending one: %v", err)
		redirect(w, r, target)
		return
	}
	if len(reports) == 0 {
		target = studyCompletionURL(studyCompletionReports, language)
	}
	redirect(w, r, target)
}

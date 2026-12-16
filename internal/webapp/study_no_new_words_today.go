package webapp

import "net/http"

// setStudyNoNewWordsToday sets or undoes the learner's No new words today
// choice on today's plan from the session header's plain form (ADR 0193 §6,
// §9). Setting it is CSRF-checked and scoped to the learner's served study
// languages; both actions answer 303 to the language's session.
func (h *Handler) setStudyNoNewWordsToday(store studyNewWordsPerDayStore, disabled bool, w http.ResponseWriter, r *http.Request) {
	owner, language, ok := h.studyLanguageForm(w, r)
	if !ok {
		return
	}
	if err := h.setStudyNoNewWordsTodayValue(r.Context(), store, owner, language, disabled, h.now()); err != nil {
		fail(w, err)
		return
	}
	redirect(w, r, studyLanguagePath(pageKindStudy, language))
}

package webapp

import (
	"net/http"
	"slices"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
)

// setStudyNoNewWordsToday sets or undoes the learner's No new words today
// choice on today's plan from the session header's plain form (ADR 0193 §6,
// §9). Setting it is CSRF-checked and scoped to the learner's served study
// languages; both actions answer 303 to the language's session.
func (h *Handler) setStudyNoNewWordsToday(store studyNewWordsPerDayStore, disabled bool, w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	owner := user(r).ID
	language := canonicalization.NormalizeLanguage(r.FormValue("language"))
	if language == "" || !h.services.StudyAvailable(language) {
		http.NotFound(w, r)
		return
	}
	shell, err := h.loadShellView(r.Context(), owner)
	if err != nil {
		fail(w, err)
		return
	}
	if !slices.ContainsFunc(shell.Options, func(option activeStudyLanguageOption) bool { return option.Language == language }) {
		http.NotFound(w, r)
		return
	}
	if err := h.setStudyNoNewWordsTodayValue(r.Context(), store, owner, language, disabled, h.now()); err != nil {
		fail(w, err)
		return
	}
	redirect(w, r, studyLanguagePath(pageKindStudy, language))
}

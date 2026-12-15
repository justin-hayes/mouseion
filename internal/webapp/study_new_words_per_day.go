package webapp

import (
	"net/http"
	"slices"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// setStudyNewWordsPerDay stores the language's New words a day setting from the
// plain form on its Study page (ADR 0193 §3, §9). Only the next daily plan made
// uses it; today's plan keeps its cards. The language must be one Study serves
// and one of the learner's study languages; an unknown value is a bad request.
func (h *Handler) setStudyNewWordsPerDay(store studyNewWordsPerDayStore, w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	owner := user(r).ID
	language := canonicalization.NormalizeLanguage(r.FormValue("language"))
	if language == "" || !h.services.StudyAvailable(language) {
		http.NotFound(w, r)
		return
	}
	value, valid := domain.ParseStudyNewWordsPerDay(r.FormValue("new_words_per_day"))
	if !valid {
		http.Error(w, "invalid New words a day", http.StatusBadRequest)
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
	if err := store.SetStudyNewWordsPerDay(r.Context(), owner, language, value, h.now()); err != nil {
		fail(w, err)
		return
	}
	redirect(w, r, studyLanguagePath(pageKindStudy, language))
}

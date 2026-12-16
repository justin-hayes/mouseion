package webapp

import (
	"net/http"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// setStudyNewWordsPerDay stores the language's New words a day setting from the
// plain form on its Study details page and re-plans the rest of today in the
// same operation (ADR 0193 §3, §6, §9; ADR 0194 §2). The language must be one
// Study serves and one of the learner's study languages; an unknown value is a
// bad request.
func (h *Handler) setStudyNewWordsPerDay(store studyNewWordsPerDayStore, w http.ResponseWriter, r *http.Request) {
	owner, language, ok := h.studyLanguageForm(w, r)
	if !ok {
		return
	}
	value, valid := domain.ParseStudyNewWordsPerDay(r.FormValue("new_words_per_day"))
	if !valid {
		http.Error(w, "invalid New words a day", http.StatusBadRequest)
		return
	}
	if err := h.setStudyNewWordsPerDayValue(r.Context(), store, owner, language, value, h.now()); err != nil {
		fail(w, err)
		return
	}
	redirect(w, r, studyLanguagePath(pageKindStudyDetails, language)+"?saved=new-words-per-day")
}

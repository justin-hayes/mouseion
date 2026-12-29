package webapp

import (
	"log"
	"net/http"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// setStudyNewWordsPerDay stores the language's New words a day setting from the
// plain form on its Study details page and lowers the rest of today in the same
// operation (ADR 0193 A1, §3, §9; ADR 0195 §2). A change from the effective
// previous value queues Study preparation best-effort, and a raise returns to
// Study details with the next-Study-day notice. The language must be one Study
// serves and one of the learner's study languages; an unknown value is a bad
// request.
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
	previous, err := store.StudyNewWordsPerDay(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	if err := h.setStudyNewWordsPerDayValue(r.Context(), store, owner, language, value, h.now()); err != nil {
		fail(w, err)
		return
	}
	if value != previous && h.services.Study != nil {
		// The setting is already saved; preparation is best effort.
		if err := h.services.Study.EnqueueStudyPreparation(r.Context(), owner, language); err != nil {
			log.Printf("mouseion: enqueue study preparation: %v", err)
		}
	}
	saved := "new-words-per-day"
	if value > previous {
		saved = "new-words-per-day-next-day"
	}
	redirect(w, r, studyLanguagePath(pageKindStudyDetails, language)+"?saved="+saved)
}

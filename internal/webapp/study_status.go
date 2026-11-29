package webapp

import (
	"log"
	"net/http"
	"net/url"
	"slices"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
)

// setStudyStatus records the Study status the learner chose for a study
// language on the Study overview (ADR 0145). It changes no progress or material, and choosing Acquiring queues planning. A language Study does not
// serve, or that is not one of the learner's study languages, is refused: a
// status never adds a study language.
func (h *Handler) setStudyStatus(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	owner := user(r).ID
	language := canonicalization.NormalizeLanguage(r.FormValue("language"))
	status, valid := domain.ParseStudyStatus(r.FormValue("status"))
	if language == "" || !study.Available(language) {
		http.NotFound(w, r)
		return
	}
	if !valid {
		http.Error(w, "unknown Study status", http.StatusBadRequest)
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
	if err := h.services.Store.Study.SetStudyLanguageStatus(r.Context(), owner, language, status, h.now()); err != nil {
		fail(w, err)
		return
	}
	if status == domain.StudyStatusAcquiring && h.services.Study != nil {
		// Back to Acquiring: plan new words at once, as opening Today does.
		// Best effort, as on the page: the status is already saved.
		if err := h.services.Study.EnqueueStudyPreparation(r.Context(), owner, language); err != nil {
			log.Printf("mouseion: enqueue study preparation: %v", err)
		}
	}
	redirect(w, r, "/study?"+url.Values{"status_language": {language}, "status": {string(status)}}.Encode())
}

// studyStatusNotice is the confirmation the overview shows after a status was
// chosen, from the redirect's query. It is empty unless the query names a
// listed language and a real status.
func studyStatusNotice(query url.Values, rows []studyOverviewRow) string {
	status, ok := domain.ParseStudyStatus(query.Get("status"))
	if !ok {
		return ""
	}
	for _, row := range rows {
		if row.Language == query.Get("status_language") {
			return row.Label + " is now " + status.Label() + "."
		}
	}
	return ""
}

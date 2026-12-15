package webapp

import (
	"net/http"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
)

// The Study run is retired, but its addresses still work for a learner's old
// bookmarks and a page left open from before the change. Each is a small
// redirect handler that reads no run state.

// retiredStudyRunRedirect retires Start all: an overview page left open from
// before the change still posts here, and the learner returns to the overview.
func (h *Handler) retiredStudyRunRedirect(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	redirect(w, r, "/study")
}

// retiredStudyRunPageRedirect retires the run's Continue and "All done for
// today" pages: the learner returns to the overview, whatever query the old
// address carries.
func retiredStudyRunPageRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/study", http.StatusMovedPermanently)
}

// retiredStudyScreeningRedirect sends an old Screening form post to the
// Checklist's Most common source. It records nothing: ADR 0191 §7 says an old
// form post is refused with a redirect to the Checklist (ADR 0191 §7).
func (h *Handler) retiredStudyScreeningRedirect(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	redirect(w, r, studyLanguagePath(pageKindStudyChecklistMostCommon, language))
}

// retiredStudyComingUpPostRedirect sends an old Priming picker start or old
// Primer card form post to the Checklist's Coming-up picker. It drops any old
// session ID, because sessions from before the Checklist are never resumed
// (ADR 0191 §7-§8), and it records nothing.
func (h *Handler) retiredStudyComingUpPostRedirect(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	redirect(w, r, studyChecklistComingUpPath(language))
}

// retiredStudyBatchPostRedirect retires the old New-word batch take and decline
// form posts: they check CSRF and the language, ignore the form's keep-going
// marker and visit query, and send the learner to that language's session. They
// record nothing (ADR 0193 §10).
func (h *Handler) retiredStudyBatchPostRedirect(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	redirect(w, r, studyLanguagePath(pageKindStudy, language))
}

// retiredStudyBatchPageRedirect retires the old GET addresses of the batch take
// and decline pages, sending a learner to their session in the valid language
// the old bookmark named or else the normal active Study language.
func (h *Handler) retiredStudyBatchPageRedirect(w http.ResponseWriter, r *http.Request) {
	language := canonicalization.NormalizeLanguage(r.URL.Query().Get("language"))
	if language == "" || !h.services.StudyAvailable(language) {
		language, _ = activeStudyLanguageForContext(r.Context())
	}
	http.Redirect(w, r, studyLanguagePath(pageKindStudy, language), http.StatusMovedPermanently) //nolint:gosec // language is a canonical study language and the path is fixed.
}

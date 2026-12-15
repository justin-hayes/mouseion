package webapp

import (
	"net/http"
	"strings"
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
// Primer card form post to the Checklist's Coming up source: the canonical
// session when the old form carried one, otherwise the Coming-up picker. It
// records nothing (ADR 0191 §7).
func (h *Handler) retiredStudyComingUpPostRedirect(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	sessionID := strings.TrimSpace(r.FormValue(studyPrimerSessionParam))
	redirect(w, r, h.studyPrimerSessionFallback(language, sessionID))
}

package webapp

import (
	"net/http"
	"net/url"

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

// retiredStudyPriorityRedirect retires the old Study priority Move up and Move
// down form: an overview page left open from before the change still posts
// here, and the learner returns to the overview having recorded nothing
// (ADR 0195 §4-§5).
func (h *Handler) retiredStudyPriorityRedirect(w http.ResponseWriter, r *http.Request) {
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
// form posts: they check CSRF and the language, ignore any old retired marker
// and visit query, and send the learner to that language's session. They record
// nothing (ADR 0193 §10).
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
	http.Redirect(w, r, studyLanguagePath(pageKindStudy, language), http.StatusFound) //nolint:gosec // language is a canonical study language and the path is fixed.
}

// retiredStudyStreamFormMarker reports whether an old post-Done stream form
// carries the retired marker that once kept the learner on that stream.
func retiredStudyStreamFormMarker(values url.Values) bool {
	return values.Get("keep-going") == "1" || values.Get("keep-going-start") == "1"
}

// retiredStudyStreamPageRedirect retires the unprefixed old GET address of
// the post-Done stream: the learner goes to the session in the valid language
// the old query named or else the Last study language, dropping the old query;
// with no language to resolve, the learner lands on the Study overview.
func retiredStudyStreamPageRedirect(w http.ResponseWriter, r *http.Request) {
	view := shellViewFromContext(r.Context())
	language := canonicalization.NormalizeLanguage(r.URL.Query().Get("language"))
	if view == nil || !view.hasLanguage(language) {
		language = view.lastLanguage()
	}
	if language == "" {
		redirect(w, r, "/study")
		return
	}
	redirect(w, r, studyLanguagePath(pageKindStudy, language))
}

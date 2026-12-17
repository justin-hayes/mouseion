package webapp

import (
	"net/http"
	"net/url"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
)

// Study addresses that are retired still work for a learner's old bookmarks
// and a page left open from before the change. Each is a small redirect handler
// that reads no plan or status and records nothing.

// retiredStudyAddresses are the retired Checklist, Most-common, Coming-up,
// Priming and Screening GET suffixes. They only redirect to the language's
// Study page and record nothing; their old queries, such as a skipped count or
// a session ID, are dropped (ADR 0197 §5).
var retiredStudyAddresses = map[string]bool{
	"study/checklist":                   true,
	"study/checklist/most-common":       true,
	"study/checklist/coming-up":         true,
	"study/checklist/coming-up/session": true,
	"study/priming":                     true,
	"study/priming/session":             true,
	"study/screening":                   true,
}

// retiredStudyPostAddresses are the retired Checklist Confirm, Coming-up,
// Priming, Primer and Screening form endpoints. They share one redirect handler
// that checks CSRF and the served language, then redirects to the language's
// Study page recording nothing (ADR 0197 §5).
var retiredStudyPostAddresses = []string{
	"study/checklist/most-common/confirm",
	"study/checklist/coming-up/start",
	"study/checklist/coming-up/confirm",
	"study/checklist/coming-up/cards/grades",
	"study/checklist/coming-up/cards/reveals",
	"study/checklist/coming-up/cards/discards",
	"study/checklist/coming-up/cards/reports",
	"study/priming/start",
	"study/primer/grades",
	"study/primer/reveals",
	"study/primer/already-known/undo",
	"study/primer/discards",
	"study/screening",
}

// retiredStudySessionField is the hidden session field an old Coming-up form
// carried. On the shared Discard Undo it marks a retired Coming-up submission
// that redirects without touching the discard (ADR 0196 §6).
const retiredStudySessionField = "session"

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

// redirectRetiredStudyPage sends the learner to the language's Study page
// without reading a plan or status and without recording anything.
func (h *Handler) redirectRetiredStudyPage(w http.ResponseWriter, r *http.Request, language string) {
	if language == "" {
		redirectLocal(w, r, readingPath(), "")
		return
	}
	redirectLocal(w, r, studyLanguagePath(pageKindStudy, language), "")
}

// retiredStudyPrefixedPageRedirect retires /{language}/<old suffix>: a known
// prefix resolves to its normalized language, while an unknown one falls back
// to the Last study language like any per-language page.
func (h *Handler) retiredStudyPrefixedPageRedirect(w http.ResponseWriter, r *http.Request) {
	view := shellViewFromContext(r.Context())
	language := canonicalization.NormalizeLanguage(r.PathValue("lang"))
	if view == nil {
		language = ""
	} else if !view.hasLanguage(language) {
		language = view.lastLanguage()
	}
	h.redirectRetiredStudyPage(w, r, language)
}

// retiredStudyUnprefixedPageRedirect retires the unprefixed old suffixes: a
// valid known ?language= wins, else the Last study language.
func (h *Handler) retiredStudyUnprefixedPageRedirect(w http.ResponseWriter, r *http.Request) {
	view := shellViewFromContext(r.Context())
	language := ""
	if view != nil {
		language = view.lastLanguage()
		if queried := canonicalization.NormalizeLanguage(r.URL.Query().Get("language")); view.hasLanguage(queried) {
			language = queried
		}
	}
	h.redirectRetiredStudyPage(w, r, language)
}

// retiredStudyPostRedirect retires the Checklist Confirm, Coming-up, Priming,
// Primer and Screening form endpoints. It validates CSRF and the served
// language like any Study form, ignores obsolete fields, and redirects to the
// language's Study page recording nothing (ADR 0197 §5).
func (h *Handler) retiredStudyPostRedirect(w http.ResponseWriter, r *http.Request) {
	language, ok := h.studyFormLanguage(w, r)
	if !ok {
		return
	}
	h.redirectRetiredStudyPage(w, r, language)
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

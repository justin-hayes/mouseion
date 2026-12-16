package webapp

import (
	"context"
	"net/http"
	"net/url"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
)

// Study addresses that are retired still work for a learner's old bookmarks
// and a page left open from before the change. Each is a small redirect handler
// that reads no run state and records nothing.

// retiredStudyAddresses are the retired Coming-up and Priming GET suffixes.
// They only redirect and record nothing; their old queries, such as a Primer
// session ID or a notice, are dropped (ADR 0196 §6).
var retiredStudyAddresses = map[string]bool{
	"study/checklist/coming-up":         true,
	"study/checklist/coming-up/session": true,
	"study/priming":                     true,
	"study/priming/session":             true,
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

// retiredStudyDestination is where a retired Coming-up, Priming or Primer
// address sends the learner: the Checklist's Most common page when the language
// offers it, otherwise the language's Study page. It reads decisions only and
// records nothing (ADR 0196 §6).
func (h *Handler) retiredStudyDestination(ctx context.Context, owner, language string) (string, error) {
	status, err := h.studyStatus(ctx, h.services.Store.Study, owner, language)
	if err != nil {
		return "", err
	}
	if h.studyChecklistOffered(language, status) {
		return studyLanguagePath(pageKindStudyChecklistMostCommon, language), nil
	}
	return studyLanguagePath(pageKindStudy, language), nil
}

// redirectRetiredStudyPage sends the learner to the retired address's
// destination without recording anything.
func (h *Handler) redirectRetiredStudyPage(w http.ResponseWriter, r *http.Request, language string) {
	if language == "" {
		redirectLocal(w, r, readingPath(), "")
		return
	}
	destination, err := h.retiredStudyDestination(r.Context(), user(r).ID, language)
	if err != nil {
		fail(w, err)
		return
	}
	redirectLocal(w, r, destination, "")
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

// retiredStudyComingUpPostRedirect retires the Coming-up start, confirm and
// card forms and the earlier Priming and Primer form endpoints. It validates
// CSRF and the served language like any Study form, ignores obsolete fields,
// and redirects to the retired address destination recording nothing
// (ADR 0196 §6).
func (h *Handler) retiredStudyComingUpPostRedirect(w http.ResponseWriter, r *http.Request) {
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

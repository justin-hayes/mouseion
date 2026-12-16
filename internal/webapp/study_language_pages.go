package webapp

import (
	"log"
	"net/http"
	"net/url"
	"strings"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
)

// studyLanguagePageKind names a surface whose study language is carried by the
// URL (ADR 0131), such as Corpus at /de/corpus. Reading is not one of them.
type studyLanguagePageKind string

const (
	pageKindCorpus        studyLanguagePageKind = "corpus"
	pageKindConcordance   studyLanguagePageKind = "concordance"
	pageKindSentenceStudy studyLanguagePageKind = "sentence-study"
	pageKindStudy         studyLanguagePageKind = "study"
	pageKindStudyDetails  studyLanguagePageKind = "study-details"
	pageKindStudyReports  studyLanguagePageKind = "study-reports"
	pageKindStudyEvidence studyLanguagePageKind = "study-evidence"
	// pageKindStudyChecklist is the Checklist landing address, which redirects
	// to Most common when offered and otherwise to Study (ADR 0196 §5).
	pageKindStudyChecklist studyLanguagePageKind = "study-checklist"
	// pageKindStudyChecklistMostCommon is the Most common Checklist source,
	// falling back to the Checklist landing address.
	pageKindStudyChecklistMostCommon studyLanguagePageKind = "study-checklist-most-common"
	// pageKindStudyChecklistComingUp is the Coming-up Checklist source's span
	// picker, falling back to the Checklist landing page.
	pageKindStudyChecklistComingUp studyLanguagePageKind = "study-checklist-coming-up"
	// pageKindStudyChecklistComingUpSession is one Coming-up session, addressed
	// by the ID starting it returned; a session's ID does not survive a change
	// of language.
	pageKindStudyChecklistComingUpSession studyLanguagePageKind = "study-checklist-coming-up-session"
)

// studyLanguagePage describes one per-language surface. Path is the route
// beneath the language prefix. Landing is the kind a deep page falls back to
// when the language changes (a lemma or sentence does not survive the change);
// a surface's own landing page names itself.
type studyLanguagePage struct {
	Path    string
	Landing studyLanguagePageKind
}

// studyLanguagePages is the page-kind registry every link builder, the
// resolver and the picker target read. A surface registers its route with
// Handler.perLanguage. Reading is not in it: it is one page at /reading, and
// its retired prefixed addresses redirect there.
var studyLanguagePages = map[studyLanguagePageKind]studyLanguagePage{
	pageKindCorpus:                        {Path: "corpus", Landing: pageKindConcordance},
	pageKindConcordance:                   {Path: "corpus/concordance", Landing: pageKindConcordance},
	pageKindSentenceStudy:                 {Path: "corpus/concordance/sentence", Landing: pageKindConcordance},
	pageKindStudy:                         {Path: "study", Landing: pageKindStudy},
	pageKindStudyDetails:                  {Path: "study/details", Landing: pageKindStudy},
	pageKindStudyReports:                  {Path: "study/reports", Landing: pageKindStudy},
	pageKindStudyEvidence:                 {Path: "study/evidence", Landing: pageKindStudy},
	pageKindStudyChecklist:                {Path: "study/checklist", Landing: pageKindStudyChecklist},
	pageKindStudyChecklistMostCommon:      {Path: "study/checklist/most-common", Landing: pageKindStudyChecklist},
	pageKindStudyChecklistComingUp:        {Path: "study/checklist/coming-up", Landing: pageKindStudyChecklist},
	pageKindStudyChecklistComingUpSession: {Path: "study/checklist/coming-up/session", Landing: pageKindStudyChecklistComingUp},
}

// legacyLanguagePage is a retired per-language address and the Checklist
// source page that replaced it. dropQuery is set where the old query belonged
// to the retired surface alone, such as a Primer session's ID.
type legacyLanguagePage struct {
	successor studyLanguagePageKind
	dropQuery bool
}

// legacyLanguagePages are retired addresses and the page kind that replaced
// each. The Vocabulary destination became Corpus; its addresses never return,
// so each one redirects straight to its successor in a single hop. The old
// Priming and Screening addresses redirect to the Checklist source that
// replaced them (ADR 0191 §7); an old Primer session drops its session query
// because sessions are never resumed (ADR 0190 §3).
var legacyLanguagePages = map[string]legacyLanguagePage{
	"vocabulary":                      {successor: pageKindCorpus},
	"vocabulary/concordance":          {successor: pageKindConcordance},
	"vocabulary/concordance/sentence": {successor: pageKindSentenceStudy},
	"study/screening":                 {successor: pageKindStudyChecklistMostCommon},
	"study/priming":                   {successor: pageKindStudyChecklistComingUp, dropQuery: true},
	"study/priming/session":           {successor: pageKindStudyChecklistComingUp, dropQuery: true},
}

// legacyLanguage registers the unprefixed route of a retired address. It
// resolves the study language as an unprefixed page does and redirects to the
// successor, keeping the query unless the old surface alone owned it.
func (h *Handler) legacyLanguage(path string, page legacyLanguagePage) {
	h.mux.Handle("GET /"+path, h.user(h.unprefixedLanguageRedirect(page.successor, !page.dropQuery)))
}

// legacyPrefixedPage redirects /{language}/<retired path> to the successor. A
// language the learner has nothing in recovers as the successor's own prefixed
// page would.
func (h *Handler) legacyPrefixedPage(page legacyLanguagePage) http.Handler {
	successor := page.successor
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		view := shellViewFromContext(r.Context())
		language := canonicalization.NormalizeLanguage(r.PathValue("lang"))
		rest := "/" + studyLanguagePages[successor].Path
		rawQuery := ""
		if !page.dropQuery {
			rawQuery = r.URL.RawQuery
		}
		if view == nil || !view.hasLanguage(language) {
			path, query := languageFallback(view, successor, rest, rawQuery)
			redirectLocal(w, r, path, query)
			return
		}
		redirectLocal(w, r, studyLanguagePath(successor, language), rawQuery)
	})
}

// studyLanguagePath is the address of a page kind: prefixed with the language
// when one is known, otherwise the unprefixed route.
func studyLanguagePath(kind studyLanguagePageKind, language string) string {
	page, ok := studyLanguagePages[kind]
	if !ok {
		return "/"
	}
	language = canonicalization.NormalizeLanguage(language)
	if language == "" {
		return "/" + page.Path
	}
	return "/" + language + "/" + page.Path
}

// studyLanguagePickerTarget is where the shell picker opens kind in language:
// the kind's landing page, with every language-specific detail dropped. An
// unknown kind falls back to the one Reading page.
func studyLanguagePickerTarget(kind studyLanguagePageKind, language string) string {
	landing, ok := studyLanguagePages[kind]
	if !ok {
		return readingPath()
	}
	return studyLanguagePath(landing.Landing, language)
}

// languagePrefixed is a per-language route registered through perLanguage.
type languagePrefixed struct {
	kind    studyLanguagePageKind
	handler http.Handler
	// keepLastLanguage leaves the Last study language unchanged when the page
	// renders, for a page that records nothing when opened (ADR 0195 §2).
	keepLastLanguage bool
}

// retiredReadingRedirect permanently sends a retired prefixed Reading address
// to the one Reading page. The prefix becomes the language filter, merged into
// the rest of the query. A browser caches the permanent redirect, so the target
// must be the final address.
func retiredReadingRedirect(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	values.Del(myBooksLanguageFilterParam)
	language := canonicalization.NormalizeLanguage(r.PathValue("lang"))
	location := readingPath()
	query := values.Encode()
	if language != "" {
		location += "?" + myBooksLanguageFilterParam + "=" + url.QueryEscape(language)
		if query != "" {
			location += "&" + query
		}
	} else if query != "" {
		location += "?" + query
	}
	// #nosec G710 -- the destination is the local Reading path plus the request's query.
	http.Redirect(w, r, location, http.StatusMovedPermanently)
}

// retiredLibraryRedirect permanently sends the retired unprefixed /library
// address to the one Reading page, keeping its query.
func retiredLibraryRedirect(w http.ResponseWriter, r *http.Request) {
	location := readingPath()
	if encoded := r.URL.Query().Encode(); encoded != "" {
		location += "?" + encoded
	}
	// #nosec G710 -- the destination is the local Reading path plus the request's query.
	http.Redirect(w, r, location, http.StatusMovedPermanently)
}

// perLanguage registers a GET surface. It is served under /{language}/<path>,
// and its unprefixed route redirects to the prefixed form.
func (h *Handler) perLanguage(kind studyLanguagePageKind, handler http.HandlerFunc) {
	h.perLanguagePrefixedOnly(kind, handler)
	page := studyLanguagePages[kind]
	h.mux.Handle("GET /"+page.Path, h.user(h.unprefixedLanguagePage(kind)))
}

// perLanguageReadOnly registers a GET surface like perLanguage but keeps the
// Last study language unchanged when the page renders. The Study details page
// records nothing when opened (ADR 0195 §2).
func (h *Handler) perLanguageReadOnly(kind studyLanguagePageKind, handler http.HandlerFunc) {
	h.registerLanguagePage(kind, handler, true)
	page := studyLanguagePages[kind]
	h.mux.Handle("GET /"+page.Path, h.user(h.unprefixedLanguagePage(kind)))
}

// perLanguagePrefixedOnly registers a GET surface served only under
// /{language}/<path>; its unprefixed route is registered by the caller.
func (h *Handler) perLanguagePrefixedOnly(kind studyLanguagePageKind, handler http.HandlerFunc) {
	h.registerLanguagePage(kind, handler, false)
}

func (h *Handler) registerLanguagePage(kind studyLanguagePageKind, handler http.HandlerFunc, keepLastLanguage bool) {
	page := studyLanguagePages[kind]
	if h.languagePages == nil {
		h.languagePages = map[string]languagePrefixed{}
	}
	h.languagePages[page.Path] = languagePrefixed{kind: kind, handler: handler, keepLastLanguage: keepLastLanguage}
}

// isLanguageSegment reports whether a path segment has the shape of a language
// prefix: a two or three letter code, optionally with a locale or script
// suffix such as de-DE or de_DE. Every other first segment of a route is longer
// or not of this shape, so the shape alone separates a prefix from a route.
func isLanguageSegment(segment string) bool {
	code, suffix, hasSuffix := strings.Cut(strings.ReplaceAll(segment, "_", "-"), "-")
	if len(code) < 2 || len(code) > 3 || !isASCIIAlpha(code) {
		return false
	}
	return !hasSuffix || (len(suffix) >= 2 && len(suffix) <= 8 && isASCIIAlpha(suffix))
}

func isASCIIAlpha(value string) bool {
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

// matchLanguagePage finds the per-language route for /{language}/<path>.
func (h *Handler) matchLanguagePage(r *http.Request) (http.Handler, bool) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return nil, false
	}
	prefix, rest, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if !ok || !isLanguageSegment(prefix) {
		return nil, false
	}
	// Reading's retired prefixed addresses keep working: the language becomes
	// the language filter on the one Reading page. The retired Switch page also
	// lands there.
	switch rest {
	case "reading", "library":
		r.SetPathValue("lang", prefix)
		return h.user(http.HandlerFunc(retiredReadingRedirect)), true
	case "reading/switch":
		r.SetPathValue("lang", prefix)
		return h.user(http.HandlerFunc(h.switchReadingPage)), true
	case "study/keep-going":
		// The retired post-Done stream redirects to the language's Today
		// session, whatever query the old address carries.
		r.SetPathValue("lang", prefix)
		return h.user(h.legacyPrefixedPage(legacyLanguagePage{successor: pageKindStudy, dropQuery: true})), true
	}
	if retired, ok := legacyLanguagePages[rest]; ok {
		r.SetPathValue("lang", prefix)
		return h.user(h.legacyPrefixedPage(retired)), true
	}
	page, ok := h.languagePages[rest]
	if !ok {
		return nil, false
	}
	r.SetPathValue("lang", prefix)
	return h.user(h.prefixedLanguagePage(page)), true
}

// prefixedLanguagePage resolves the prefix to a page language. A language the
// learner has no Books or vocabulary in redirects to the same page under the
// Last study language; a non-canonical spelling redirects to the canonical one.
func (h *Handler) prefixedLanguagePage(page languagePrefixed) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		view := shellViewFromContext(r.Context())
		raw := r.PathValue("lang")
		language := canonicalization.NormalizeLanguage(raw)
		rest := strings.TrimPrefix(r.URL.Path, "/"+raw)
		if view == nil || !view.hasLanguage(language) {
			path, rawQuery := languageFallback(view, page.kind, rest, r.URL.RawQuery)
			redirectLocal(w, r, path, rawQuery)
			return
		}
		if language != raw {
			redirectLocal(w, r, "/"+language+rest, r.URL.RawQuery)
			return
		}
		changed := view.LastLanguage != language
		view.LastLanguage = language
		view.PageLanguage = language
		view.PageKind = page.kind
		if page.keepLastLanguage || !changed {
			page.handler.ServeHTTP(w, r)
			return
		}
		// The Last study language is recorded only once the page renders: a
		// refused request, such as a stale Browse origin, leaves it alone.
		recorder := &lastLanguageRecorder{ResponseWriter: w, record: func() error {
			return h.services.Store.Shell.SetActiveStudyLanguage(r.Context(), user(r).ID, language)
		}}
		page.handler.ServeHTTP(recorder, r)
	})
}

// lastLanguageRecorder records the page's language as the Last study language
// when the response commits with a success status, before any byte is sent.
type lastLanguageRecorder struct {
	http.ResponseWriter
	record    func() error
	committed bool
}

func (w *lastLanguageRecorder) WriteHeader(status int) {
	if !w.committed {
		w.committed = true
		if status >= http.StatusOK && status < http.StatusMultipleChoices {
			if err := w.record(); err != nil {
				log.Printf("mouseion: record last study language: %v", err)
			}
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *lastLanguageRecorder) Write(body []byte) (int, error) {
	if !w.committed {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *lastLanguageRecorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// languageFallback is where a prefix the learner has nothing in recovers to: the
// same page under the Last study language, or the unprefixed page when the
// learner has none. A deep page (a sentence) does not survive the change of
// language, so it goes to its surface's landing page with its query dropped,
// as the picker does.
func languageFallback(view *shellView, kind studyLanguagePageKind, rest, rawQuery string) (path, query string) {
	if view == nil || view.LastLanguage == "" {
		return rest, rawQuery
	}
	if landing := studyLanguagePages[kind].Landing; landing != kind {
		return studyLanguagePath(landing, view.LastLanguage), ""
	}
	return "/" + view.LastLanguage + rest, rawQuery
}

// unprefixedLanguagePage redirects an unprefixed address to the prefixed form.
// The Last study language is used. A learner with no study language has no
// surface to show, so every one redirects to Reading.
func (h *Handler) unprefixedLanguagePage(kind studyLanguagePageKind) http.Handler {
	return h.unprefixedLanguageRedirect(kind, true)
}

// unprefixedLanguageRedirect is unprefixedLanguagePage with the choice whether
// a retired address keeps its query. An old ?language= link keeps its language
// when the learner has it, and the parameter is stripped either way.
func (h *Handler) unprefixedLanguageRedirect(kind studyLanguagePageKind, keepQuery bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		view := shellViewFromContext(r.Context())
		language := view.lastLanguage()
		query := r.URL.Query()
		if queried := canonicalization.NormalizeLanguage(query.Get("language")); view.hasLanguage(queried) {
			language = queried
		}
		query.Del("language")
		rawQuery := query.Encode()
		if !keepQuery {
			rawQuery = ""
		}
		if language == "" {
			// Without a study language the surface has nothing to show; the one
			// Reading page says how to begin.
			redirectLocal(w, r, readingPath(), "")
			return
		}
		redirectLocal(w, r, studyLanguagePath(kind, language), rawQuery)
	})
}

// redirectLocal redirects to a local path with an already encoded query. HTMX
// partial requests navigate the whole page, as Reading redirects do.
func redirectLocal(w http.ResponseWriter, r *http.Request, path, rawQuery string) {
	if rawQuery != "" {
		path += "?" + rawQuery
	}
	redirectMyBooksBrowse(w, r, path)
}

// studyLanguageSwitch is the picker's GET target. It resolves the current page
// kind and the chosen language into the prefixed URL.
func (h *Handler) studyLanguageSwitch(w http.ResponseWriter, r *http.Request) {
	view := shellViewFromContext(r.Context())
	language := canonicalization.NormalizeLanguage(strings.TrimSpace(r.URL.Query().Get("lang")))
	if language == "" {
		redirect(w, r, readingPath())
		return
	}
	if view == nil || !view.hasLanguage(language) {
		http.Error(w, "choose a current study language", http.StatusBadRequest)
		return
	}
	redirect(w, r, studyLanguagePickerTarget(studyLanguagePageKind(r.URL.Query().Get("to")), language))
}

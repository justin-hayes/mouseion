package webapp

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
)

type activeStudyLanguageOption struct {
	domain.StudyLanguage
	HasBooks   bool
	NewArrival bool
}

// shellView is the per-request shell state. LastLanguage is the Last study
// language (ADR 0131): the remembered value that resolves unprefixed URLs and
// navigation links, never the language of the page in view. PageLanguage is the
// language of the page: the URL's prefix on a per-language page, or the Book's
// language on a Book-addressed page. PageKind is set only while a per-language
// page renders.
type shellView struct {
	LastLanguage string
	PageLanguage string
	PageKind     studyLanguagePageKind
	Options      []activeStudyLanguageOption
	// StudyDue is the reviews still due today across every listed language
	// Study serves: the Study tab's due chip. Zero hides the chip. Read it with
	// studyDue.
	StudyDue int
	// due is the grouped due count, read at most once per render.
	due dueRead
	// status is the Study status of each language, read at most once per render:
	// the chip leaves out Paused languages.
	status statusRead
	// available reports whether Study serves a language. A nil value uses
	// study.Available, the same default as a Handler without a StudyAvailable.
	available func(language string) bool
	// pageDue is the counts pages have already read and reconciled, by language.
	// They replace the grouped count's figure for that language.
	pageDue map[string]int
	// activity is the header's count of Books in preparation and of Books
	// that need attention, read once per render on first use.
	activity activityRead
}

// dueRead is the grouped due count of one render: every language's count from
// one query at one instant, read on first use. Its failure is its error.
type dueRead struct {
	// load reads every language's count in one query at now.
	load func(ctx context.Context, now time.Time) (map[string]int, error)
	// now is the instant the one read counts at.
	now        time.Time
	done       bool
	byLanguage map[string]int
	err        error
}

// statusRead is the Study status of every language, read on first use. A
// failed read is logged, remembered and returned again; the due chip is hidden
// then, since the non-Paused total is unavailable.
type statusRead struct {
	load       func(ctx context.Context) (map[string]domain.StudyStatus, error)
	done       bool
	byLanguage map[string]domain.StudyStatus
	err        error
}

// statuses is the Study status of every language, read once per request on
// first use and shared by the chip and the Study overview.
func (v *shellView) statuses(ctx context.Context) (map[string]domain.StudyStatus, error) {
	if !v.status.done && v.status.load != nil {
		if v.status.byLanguage, v.status.err = v.status.load(ctx); v.status.err != nil {
			log.Printf("mouseion: read study statuses: %v", v.status.err)
			v.status.byLanguage = nil
		}
		v.status.done = true
	}
	return v.status.byLanguage, v.status.err
}

func (v *shellView) failed() bool { return v.due.err != nil }

// studyAvailable reports whether Study serves a language. A shell without one
// uses study.Available, like a Handler without a StudyAvailable.
func (v *shellView) studyAvailable(language string) bool {
	if v == nil || v.available == nil {
		return study.Available(language)
	}
	return v.available(language)
}

// studyDue is the Study tab's due count: the sum over the listed languages
// Study serves that are not Paused (Maintaining counts), each taken from the page's own reconciled count when it has one
// and from the grouped read otherwise. The grouped read happens once, on first
// use. When it fails, or the status read does, the error is logged and the count is shown only if every
// served language has a page count, so the total is still complete (a failed status read always hides the chip, as Paused languages cannot be told apart); otherwise
// the chip is hidden: the shell degrades, the page keeps serving.
func (v *shellView) studyDue(ctx context.Context) int {
	if v == nil {
		return 0
	}
	if v.due.load == nil && len(v.pageDue) == 0 {
		return v.StudyDue
	}
	if _, err := v.dueCounts(ctx); err != nil {
		log.Printf("mouseion: count study reviews due: %v", err)
	}
	v.StudyDue = 0
	statuses, statusErr := v.statuses(ctx)
	if statusErr != nil {
		return 0
	}
	for _, option := range v.Options {
		if !v.studyAvailable(option.Language) || domain.StudyStatusOf(statuses, option.Language) == domain.StudyStatusPaused {
			continue
		}
		if due, ok := v.pageDue[option.Language]; ok {
			v.StudyDue += due
			continue
		}
		if v.failed() {
			v.StudyDue = 0
			return 0
		}
		v.StudyDue += v.due.byLanguage[option.Language]
	}
	return v.StudyDue
}

// dueCounts is the grouped due count, read once per render on first use and
// shared by the chip, Today and the Study overview's rows, so they cannot
// disagree. A failed read is remembered and returned again.
func (v *shellView) dueCounts(ctx context.Context) (map[string]int, error) {
	if !v.due.done && v.due.load != nil {
		v.due.byLanguage, v.due.err = v.due.load(ctx, v.due.now)
		v.due.done = true
	}
	return v.due.byLanguage, v.due.err
}

// setStudyDue records the count a page has already read for its language, so
// the chip shows the page's own value for that language.
func (v *shellView) setStudyDue(language string, due int) {
	if v.pageDue == nil {
		v.pageDue = map[string]int{}
	}
	v.pageDue[language] = due
}

// hasLanguage reports whether language is one of the learner's study or known
// vocabulary languages.
func (v *shellView) hasLanguage(language string) bool {
	if v == nil || language == "" {
		return false
	}
	for _, option := range v.Options {
		if option.Language == language {
			return true
		}
	}
	return false
}

// lastLanguage is the Last study language, empty for a nil view.
func (v *shellView) lastLanguage() string {
	if v == nil {
		return ""
	}
	return v.LastLanguage
}

// pageLanguage is the language the page in view is about: the URL's prefix on a
// per-language page, otherwise the Last study language.
func (v *shellView) pageLanguage() string {
	if v.PageLanguage != "" {
		return v.PageLanguage
	}
	return v.LastLanguage
}

// pageLanguageOrEmpty is pageLanguage, empty for a nil view.
func (v *shellView) pageLanguageOrEmpty() string {
	if v == nil {
		return ""
	}
	return v.pageLanguage()
}

type shellViewContextKey struct{}

// studyLanguageName is a study language's name as the shell shows it: the
// endonym for a deployment language, otherwise the display name and code.
func studyLanguageName(option activeStudyLanguageOption) string {
	switch option.Language {
	case "de":
		return "Deutsch"
	case "it":
		return "Italiano"
	case "el":
		return "Ελληνικά"
	case "grc", "la":
		// The catalog records the curated display name; never append a code.
		return option.DisplayName
	}
	return option.DisplayName + " (" + option.Language + ")"
}

func activeStudyLanguageLabel(option activeStudyLanguageOption) string {
	label := studyLanguageName(option)
	if !option.HasBooks {
		label += " (no books)"
	}
	if option.NewArrival {
		label += " (new)"
	}
	return label
}

func shellViewFromContext(ctx context.Context) *shellView {
	view, ok := ctx.Value(shellViewContextKey{}).(*shellView)
	if !ok {
		return nil
	}
	return view
}

func activeStudyLanguageForContext(ctx context.Context) (language, label string) {
	view := shellViewFromContext(ctx)
	if view == nil {
		return "", ""
	}
	language = view.pageLanguage()
	for _, option := range view.Options {
		if option.Language == language {
			return language, option.DisplayName
		}
	}
	return language, language
}

// showStudyLanguagePicker reports whether the shell shows the picker: only on a
// per-language page, whose URL names a language. Job status, the Catalog, and
// Book-addressed pages (whose language is the Book's) have no picker.
func showStudyLanguagePicker(view *shellView, context NavigationContext) bool {
	return view != nil && len(view.Options) > 0 && context != NavigationCatalogs && view.PageKind != ""
}

// shellNavigationPath is a primary navigation link: the page kind under the
// Last study language.
func shellNavigationPath(ctx context.Context, kind studyLanguagePageKind) string {
	return studyLanguagePath(kind, shellViewFromContext(ctx).lastLanguage())
}

func (h *Handler) loadShellView(ctx context.Context, owner string) (*shellView, error) {
	studyLanguages, err := h.services.Store.Shell.ListStudyLanguages(ctx, owner)
	if err != nil {
		return nil, err
	}
	progressLanguages, err := h.services.Store.Shell.ListStudyProgressLanguages(ctx, owner)
	if err != nil {
		return nil, err
	}
	stored, err := h.services.Store.Shell.GetStoredActiveStudyLanguage(ctx, owner)
	if err != nil {
		return nil, err
	}
	recent, err := h.services.Store.Shell.MostRecentlyActivatedStudyLanguage(ctx, owner)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	recent = canonicalization.NormalizeLanguage(recent)
	stored = canonicalization.NormalizeLanguage(stored)
	active := domain.ResolveActiveStudyLanguage(studyLanguages, stored, recent)
	// A language with Study progress stays selectable after its last Book is removed.
	if !studyLanguagePresent(studyLanguages, stored) && studyLanguagePresent(progressLanguages, stored) {
		active = stored
	}
	view := &shellView{
		LastLanguage: active,
		available:    h.services.StudyAvailable,
	}
	for _, language := range studyLanguages {
		view.Options = append(view.Options, activeStudyLanguageOption{
			StudyLanguage: language,
			HasBooks:      true,
			NewArrival:    language.Language == recent && language.Language != view.LastLanguage,
		})
	}
	for _, language := range progressLanguages {
		if studyLanguagePresent(studyLanguages, language.Language) {
			continue
		}
		view.Options = append(view.Options, activeStudyLanguageOption{StudyLanguage: language})
	}
	return view, nil
}

// studyStatusLoader reads the Study status of every language the learner chose
// one for. The chip is unaffected when the handler has no Study store.
func (h *Handler) studyStatusLoader(owner string) func(context.Context) (map[string]domain.StudyStatus, error) {
	return func(ctx context.Context) (map[string]domain.StudyStatus, error) {
		if h.services.Store.Study == nil {
			return nil, nil
		}
		return h.services.Store.Study.StudyLanguageStatuses(ctx, owner)
	}
}

// studyDueLoader reads the due count of every language in one query. The chip
// is absent, the counts empty, when the handler has no Study store.
func (h *Handler) studyDueLoader(owner string) func(context.Context, time.Time) (map[string]int, error) {
	return func(ctx context.Context, now time.Time) (map[string]int, error) {
		if h.services.Store.Study == nil {
			return nil, nil
		}
		return h.services.Store.Study.CountStudyReviewsDueByLanguage(ctx, owner, now)
	}
}

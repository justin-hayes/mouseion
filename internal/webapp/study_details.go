package webapp

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyDetailsView is one language's Study details page: its Study status
// control, New words a day setting, Checklist entry with figures, and links to
// Reported words, Discarded words and Study evidence (ADR 0194 §2).
type studyDetailsView struct {
	Language, LanguageLabel string
	Status                  domain.StudyStatus
	NewWordsPerDay          domain.StudyNewWordsPerDay
	Checklist               *studyChecklistEntry
	Discarded               int
	DiscardsUnavailable     bool
	// Notice is the confirmation derived from persisted state after a saved
	// setting, or empty.
	Notice string
}

// overviewRow is the language's rendered row facts, for the shared Checklist
// and Discarded link helpers.
func (v studyDetailsView) overviewRow() studyOverviewRow {
	return studyOverviewRow{
		Language: v.Language, Label: v.LanguageLabel, Available: true,
		Status: v.Status, Checklist: v.Checklist,
		Discarded: v.Discarded, DiscardsUnavailable: v.DiscardsUnavailable,
	}
}

// studyDetails serves /{language}/study/details: the language's settings and
// links (ADR 0194 §2). Opening it prepares nothing and records nothing: it
// makes or tops up no daily plan, reconciles no reports, enqueues no work and
// leaves the Last study language unchanged. A language Study does not serve is
// not found.
func (h *Handler) studyDetails(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, label := activeStudyLanguageForContext(r.Context())
	if language == "" || !h.services.StudyAvailable(language) {
		http.NotFound(w, r)
		return
	}
	// The shell's due chip normally makes every served language's missing plan;
	// this page records nothing, so its chip only reads the grouped count.
	if shell := shellViewFromContext(r.Context()); shell != nil {
		shell.due = dueRead{load: h.studyDueReadOnlyLoader(owner), now: h.now()}
	}
	status, err := h.studyStatus(r.Context(), h.services.Store.Study, owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	setting, err := h.services.Store.Study.StudyNewWordsPerDay(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	row := studyOverviewRow{Language: language, Label: label}
	h.studyOverviewDiscarded(r.Context(), h.services.Store.Study, owner, &row)
	view := studyDetailsView{
		Language: language, LanguageLabel: label,
		Status: status, NewWordsPerDay: setting,
		Checklist:           h.studyChecklistLinkReadOnly(r.Context(), owner, language, status),
		Discarded:           row.Discarded,
		DiscardsUnavailable: row.DiscardsUnavailable,
		Notice:              studyDetailsNotice(r.URL.Query(), label, status, setting),
	}
	render(w, r, StudyDetailsPage(user(r), h.csrf(w, r), view))
}

// studyDetailsNotice is the confirmation the Study details page shows from an
// allowlisted saved value, derived from the persisted state rather than the
// query's text.
func studyDetailsNotice(query url.Values, label string, status domain.StudyStatus, setting domain.StudyNewWordsPerDay) string {
	switch query.Get("saved") {
	case "status":
		return label + " is now " + status.Label() + "."
	case "new-words-per-day":
		return label + ": New words a day is now " + strconv.Itoa(int(setting)) + "."
	}
	return ""
}

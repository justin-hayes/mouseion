package webapp

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyDetailsView is one language's Study details page: its Study status
// control, New words a day setting, links to Reported words, Discarded words,
// Marked known words and Study evidence, and what Study is preparing and what
// has left it (ADR 0195 §2, ADR 0206 §9).
type studyDetailsView struct {
	Language, LanguageLabel string
	Status                  domain.StudyStatus
	NewWordsPerDay          domain.StudyNewWordsPerDay
	Discarded               int
	DiscardsUnavailable     bool
	KnownMarked             int
	KnownMarksUnavailable   bool
	// Counts and IdiomCounts are the preparation counts, absent when all zero.
	Counts      domain.StudyMaterialCounts
	IdiomCounts domain.StudyMaterialCounts
	// WaitingForSentence, NoSuitableContext and Withdrawn name the words a
	// correction or report took out of Today, as Study details lists them.
	WaitingForSentence []string
	NoSuitableContext  []string
	Withdrawn          []string
	// Reintroducing is how many due reviews await a new sentence after a
	// correction, absent at zero.
	Reintroducing int
	// WaitingWords is how many new words wait for a sentence in Read text,
	// absent at zero.
	WaitingWords int
	// FirstMaterial is how many due reviews wait for their first sentence to
	// be prepared, absent at zero.
	FirstMaterial int
	// Held is how many words an open Wrong-word report holds, absent at zero.
	Held int
	// SourceNotices are the imported-source notices, absent when none.
	SourceNotices []string
	// Notice is the confirmation derived from persisted state after a saved
	// setting, or empty.
	Notice string
}

// studyDetails serves /{language}/study/details: the language's settings and
// links (ADR 0195 §2). Opening it prepares nothing and records nothing: it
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
	progress, err := h.services.Store.Study.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	counts, idiomCounts, err := h.newWordMaterialCounts(r, h.services.Store.Study, owner, language, progress)
	if err != nil {
		fail(w, err)
		return
	}
	firstMaterial, reintroducing := h.countAwaitingMaterial(progress, h.now())
	withdrawn, err := h.listWithdrawnWords(r.Context(), h.services.Store.Study, owner, language, progress)
	if err != nil {
		fail(w, err)
		return
	}
	facts, err := h.services.Store.Study.StudyEvidence(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	held, err := h.studyHeldCount(r.Context(), h.services.Store.Study, owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	sourceView := studyPageView{Language: language, IdiomsInStudy: studyHoldsIdioms(progress)}
	sourceNotices := h.pageSourceNotices(r.Context(), h.services.Store.Study, owner, sourceView)
	row := studyOverviewRow{Language: language, Label: label}
	h.studyOverviewDiscarded(r.Context(), h.services.Store.Study, owner, &row)
	view := studyDetailsView{
		Language: language, LanguageLabel: label,
		Status: status, NewWordsPerDay: setting,
		Discarded:             row.Discarded,
		DiscardsUnavailable:   row.DiscardsUnavailable,
		KnownMarked:           row.KnownMarked,
		KnownMarksUnavailable: row.KnownMarksUnavailable,
		Counts:                counts,
		IdiomCounts:           idiomCounts,
		WaitingForSentence:    withdrawn.WaitingForSentence,
		NoSuitableContext:     withdrawn.NoSuitableContext,
		Withdrawn:             withdrawn.Withdrawn,
		Reintroducing:         reintroducing,
		WaitingWords:          facts.WaitingWords,
		FirstMaterial:         firstMaterial,
		Held:                  held,
		SourceNotices:         sourceNotices,
		Notice:                studyDetailsNotice(r.URL.Query(), label, status, setting),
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
	case "status-next-day":
		return label + " is now " + status.Label() + ". New cards start with your next Study day."
	case "new-words-per-day":
		return label + ": New words a day is now " + strconv.Itoa(int(setting)) + "."
	case "new-words-per-day-next-day":
		return label + ": New words a day is now " + strconv.Itoa(int(setting)) + ". The extra words start with your next Study day."
	}
	return ""
}

package webapp

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"strconv"

	"github.com/a-h/templ"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// vocabularyProblem names why the Corpus Vocabulary view could not show its
// list. A problem is never rendered as an empty or partial result.
type vocabularyProblem string

const (
	vocabularyReady          vocabularyProblem = ""
	vocabularyFailed         vocabularyProblem = "failed"
	vocabularyTimedOut       vocabularyProblem = "timed_out"
	vocabularyChanged        vocabularyProblem = "changed"
	vocabularyPageMalformed  vocabularyProblem = "page_malformed"
	vocabularyPageOutOfRange vocabularyProblem = "page_out_of_range"
)

// vocabularyAddress is the canonical address state of the Corpus Vocabulary
// view. Later tickets extend this one struct and its parser and builder with
// the filters (book, q, state, pos), sort, upcoming, and row focus rather than
// adding a second parser or link builder.
type vocabularyAddress struct {
	Page     int
	Revision string
}

// vocabularyAddressValues is the one place Vocabulary address fields become
// query parameters. url.Values.Encode keeps keys alphabetical and default
// values stay out of links.
func vocabularyAddressValues(address vocabularyAddress) url.Values {
	values := url.Values{}
	if address.Page > 1 {
		values.Set("page", strconv.Itoa(address.Page))
	}
	if address.Revision != "" {
		values.Set("rev", address.Revision)
	}
	return values
}

// vocabularyURL builds the canonical address of the Vocabulary view for one
// language and address. Every Vocabulary link and form uses this builder.
func vocabularyURL(language string, address vocabularyAddress) string {
	base := studyLanguagePath(pageKindVocabulary, language)
	if encoded := vocabularyAddressValues(address).Encode(); encoded != "" {
		return base + "?" + encoded
	}
	return base
}

// parseVocabularyPage reads one decimal page number or reports that the value
// is malformed. An empty value is the first page.
func parseVocabularyPage(raw string) (int, bool) {
	if raw == "" {
		return 1, true
	}
	for _, r := range raw {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	page, err := strconv.Atoi(raw)
	if err != nil || page < 1 {
		return 0, false
	}
	return page, true
}

// parseVocabularyAddress reads the Vocabulary address from the query. It
// validates only syntax here; evidence checks happen after the read. Later
// tickets add the remaining syntax checks in the order decisions.md fixes:
// page, state, pos, sort, upcoming.
func parseVocabularyAddress(values url.Values) (vocabularyAddress, vocabularyProblem, int) {
	address := vocabularyAddress{Page: 1, Revision: values.Get("rev")}
	page, ok := parseVocabularyPage(values.Get("page"))
	if !ok {
		return address, vocabularyPageMalformed, http.StatusBadRequest
	}
	address.Page = page
	return address, vocabularyReady, http.StatusOK
}

// vocabularyPageURL is another page of the same Vocabulary list at the loaded
// evidence revision.
func vocabularyPageURL(page int, view vocabularyView) string {
	address := view.Address
	address.Page = page
	address.Revision = view.Page.CorpusRevision
	return vocabularyURL(view.Language, address)
}

// vocabularyRefreshURL re-checks count readiness at the same filters and page
// with the stale revision dropped. It never requeues work.
func vocabularyRefreshURL(view vocabularyView) string {
	address := view.Address
	address.Revision = ""
	return vocabularyURL(view.Language, address)
}

// vocabularyFirstPageURL restarts the list at its first page, keeping the
// applied filters and dropping any stale page or revision.
func vocabularyFirstPageURL(view vocabularyView) string {
	address := view.Address
	address.Page = 1
	address.Revision = ""
	return vocabularyURL(view.Language, address)
}

// vocabularyClearFiltersURL drops the filters, resets the page and revision,
// and keeps the selected Books and sort. No filter exists yet, so today it is
// the first page of the same list; later filter tickets extend it here.
func vocabularyClearFiltersURL(view vocabularyView) string {
	return vocabularyFirstPageURL(view)
}

// vocabularyView is the state of the Corpus Vocabulary page.
type vocabularyView struct {
	Language      string
	Address       vocabularyAddress
	RequestedPage string
	Query         domain.VocabularyBrowseQuery
	Page          domain.VocabularyBrowsePage
	Rows          []vocabularyRow
	Problem       vocabularyProblem
}

// vocabularyRow is one word in the Vocabulary list with its Study state.
type vocabularyRow struct {
	domain.VocabularyBrowseRow
	State bookWordState
}

// vocabularySubtitle says what the Vocabulary view is for, naming the study
// language in English ("German"). It is empty when the page has no language.
func vocabularySubtitle(studyLanguage string) string {
	if studyLanguage == "" {
		return ""
	}
	return "Every word in your " + englishLanguageName(studyLanguage) + " books, most frequent first."
}

// vocabularySummary is the results heading: how many words the list holds.
func vocabularySummary(view vocabularyView) string {
	noun := "words"
	if view.Page.Total == 1 {
		noun = "word"
	}
	summary := readingCoverageCount(view.Page.Total) + " " + noun
	if view.Language != "" {
		summary += " in your " + englishLanguageName(view.Language) + " books"
	}
	return summary
}

// vocabularyPageCheck refuses a page whose evidence changed or whose number
// the loaded result no longer contains. A stale revision is refused before a
// page past the end, as on a Book's word list.
func vocabularyPageCheck(address vocabularyAddress, page domain.VocabularyBrowsePage) (vocabularyProblem, int) {
	if address.Revision != "" && address.Revision != page.CorpusRevision {
		return vocabularyChanged, http.StatusConflict
	}
	if address.Page > 1 && address.Page > vocabularyBrowseLastPage(page.Total) && !page.BrowseCountsUpdating && !page.BrowseCountsUnavailable {
		return vocabularyPageOutOfRange, http.StatusNotFound
	}
	return vocabularyReady, http.StatusOK
}

// loadVocabularyView reads one page of the all-Books Vocabulary list and
// reports the HTTP status the page must carry. It deliberately asks for the
// occurrences sort, because the read defaults an empty sort to lemma order.
func (h *Handler) loadVocabularyView(ctx context.Context, r *http.Request, owner, language string) (vocabularyView, int) {
	values := r.URL.Query()
	view := vocabularyView{Language: language, RequestedPage: values.Get("page")}
	address, problem, status := parseVocabularyAddress(values)
	view.Address = address
	if problem != vocabularyReady {
		view.Problem = problem
		return view, status
	}
	query := domain.VocabularyBrowseQuery{
		Language: language, Sort: "occurrences", Page: address.Page, Revision: address.Revision,
	}
	view.Query = query
	readCtx, cancel := context.WithTimeout(ctx, h.interactiveReadTimeout())
	defer cancel()
	page, err := h.services.Store.Reading.ListVocabularyBrowsePage(readCtx, owner, language, query)
	if err != nil {
		log.Printf("mouseion: load Vocabulary list: %v", err)
		if vocabularyBrowseErrorStatus(err, readCtx) == http.StatusGatewayTimeout {
			view.Problem = vocabularyTimedOut
			return view, http.StatusGatewayTimeout
		}
		view.Problem = vocabularyFailed
		return view, http.StatusInternalServerError
	}
	view.Page = page
	if problem, status := vocabularyPageCheck(address, page); problem != vocabularyReady {
		view.Problem = problem
		return view, status
	}
	view.Rows = make([]vocabularyRow, 0, len(page.Rows))
	for _, row := range page.Rows {
		view.Rows = append(view.Rows, vocabularyRow{VocabularyBrowseRow: row, State: bookWordStateOf(row)})
	}
	return view, http.StatusOK
}

// corpusVocabularyPage serves the Corpus Vocabulary view: every word in the
// study language's Books, most frequent first.
func (h *Handler) corpusVocabularyPage(w http.ResponseWriter, r *http.Request) {
	owner := user(r)
	language, _ := activeStudyLanguageForContext(r.Context())
	view, status := h.loadVocabularyView(r.Context(), r, owner.ID, language)
	renderStatus(w, r, status, VocabularyListPageView(owner, h.csrf(w, r), view))
}

// vocabularySwapAttributes are the htmx attributes that replace the whole
// Vocabulary view region in place, pushing the address; an error status swaps
// the recovery region instead.
func vocabularySwapAttributes(href string) templ.Attributes {
	const recovery = "target:#vocabulary-recovery select:#vocabulary-recovery swap:outerHTML push:false"
	return templ.Attributes{
		"hx-get": href, "hx-target": "#vocabulary-workflow", "hx-select": "#vocabulary-workflow",
		"hx-swap": "outerHTML", "hx-push-url": "true", "hx-sync": "#vocabulary-workflow:replace",
		"hx-config": "timeout:9s", "hx-indicator": "#vocabulary-pending",
		"hx-status:409": recovery, "hx-status:4xx": recovery, "hx-status:5xx": recovery,
	}
}

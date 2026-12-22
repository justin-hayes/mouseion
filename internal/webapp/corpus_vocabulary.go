package webapp

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// vocabularyProblem names why the Corpus Vocabulary view could not show its
// list. A problem is never rendered as an empty or partial result.
type vocabularyProblem string

const (
	vocabularyReady            vocabularyProblem = ""
	vocabularyFailed           vocabularyProblem = "failed"
	vocabularyTimedOut         vocabularyProblem = "timed_out"
	vocabularyChanged          vocabularyProblem = "changed"
	vocabularyPageMalformed    vocabularyProblem = "page_malformed"
	vocabularySortMalformed    vocabularyProblem = "sort_malformed"
	vocabularyPageOutOfRange   vocabularyProblem = "page_out_of_range"
	vocabularyBooksUnavailable vocabularyProblem = "books_unavailable"
)

const (
	vocabularySortOccurrences = "occurrences"
	vocabularySortBooks       = "books"
	vocabularySortLemma       = "lemma"
)

// vocabularyAddress is the canonical address state of the Corpus Vocabulary
// view. Later tickets extend this one struct and its parser and builder with
// the filters (q, state, pos), sort, upcoming, and row focus rather than
// adding a second parser or link builder.
type vocabularyAddress struct {
	Books    []string
	Page     int
	Revision string
	// Sort is the chosen order: books or lemma; empty is the default
	// occurrences order and stays out of built links.
	Sort string
}

// vocabularyAddressSort names the active order, defaulting to occurrences.
func vocabularyAddressSort(address vocabularyAddress) string {
	if address.Sort == "" {
		return vocabularySortOccurrences
	}
	return address.Sort
}

// vocabularyCanonicalBooks drops duplicate Book ids and orders the selection
// ascending, as every built Vocabulary link must. An empty id is kept here so
// validation can refuse it with 404 "Show all Books".
func vocabularyCanonicalBooks(books []string) []string {
	if len(books) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(books))
	canonical := make([]string, 0, len(books))
	for _, book := range books {
		if _, ok := seen[book]; ok {
			continue
		}
		seen[book] = struct{}{}
		canonical = append(canonical, book)
	}
	slices.Sort(canonical)
	return canonical
}

// vocabularyAddressValues is the one place Vocabulary address fields become
// query parameters. url.Values.Encode keeps keys alphabetical and default
// values stay out of links.
func vocabularyAddressValues(address vocabularyAddress) url.Values {
	values := url.Values{}
	for _, book := range vocabularyCanonicalBooks(address.Books) {
		if book != "" {
			values.Add("book", book)
		}
	}
	if address.Page > 1 {
		values.Set("page", strconv.Itoa(address.Page))
	}
	if address.Revision != "" {
		values.Set("rev", address.Revision)
	}
	if address.Sort != "" && address.Sort != vocabularySortOccurrences {
		values.Set("sort", address.Sort)
	}
	return values
}

// vocabularyURLFromValues builds the canonical Vocabulary address from already
// canonical query values.
func vocabularyURLFromValues(language string, values url.Values) string {
	base := studyLanguagePath(pageKindVocabulary, language)
	if encoded := values.Encode(); encoded != "" {
		return base + "?" + encoded
	}
	return base
}

// vocabularyURL builds the canonical address of the Vocabulary view for one
// language and address. Every Vocabulary link and form uses this builder.
func vocabularyURL(language string, address vocabularyAddress) string {
	return vocabularyURLFromValues(language, vocabularyAddressValues(address))
}

// vocabularySortURL changes the order, keeps every other parameter, and
// starts on page 1 without a stale revision.
func vocabularySortURL(sort string, view vocabularyView) string {
	address := view.Address
	if sort == vocabularySortOccurrences {
		address.Sort = ""
	} else {
		address.Sort = sort
	}
	address.Page = 1
	address.Revision = ""
	return vocabularyURL(view.Language, address)
}

// vocabularyDefaultSortURL is the recovery link for a malformed sort: the
// default occurrences order with the other filters kept, page 1 and no
// stale revision.
func vocabularyDefaultSortURL(view vocabularyView) string {
	address := view.Address
	address.Sort = ""
	address.Page = 1
	address.Revision = ""
	return vocabularyURL(view.Language, address)
}

// vocabularySortChipAttributes are a sort link's swap attributes, plus
// aria-current on the order the list is in.
func vocabularySortChipAttributes(href string, applied bool) templ.Attributes {
	attributes := vocabularySwapAttributes(href)
	if applied {
		attributes["aria-current"] = "true"
	}
	return attributes
}

// requestedVocabularySort shows the raw sort value in a malformed-sort
// explanation, including repeated values.
func requestedVocabularySort(values url.Values) string {
	raw, present := values["sort"]
	if !present {
		return ""
	}
	return strings.Join(raw, ", ")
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

// parseVocabularySort reads the one sort parameter: absent is the default
// occurrences order, occurrences is the same default, and books or lemma are
// the alternate orders. Any other value is malformed.
func parseVocabularySort(values url.Values) (string, bool) {
	raw, present := values["sort"]
	if !present {
		return "", true
	}
	if len(raw) != 1 {
		return "", false
	}
	switch raw[0] {
	case vocabularySortOccurrences:
		return "", true
	case vocabularySortBooks, vocabularySortLemma:
		return raw[0], true
	default:
		return "", false
	}
}

// parseVocabularyAddress reads the Vocabulary address from the query. It
// validates only syntax here; evidence checks happen after the read. Later
// tickets add the remaining syntax checks in the order decisions.md fixes:
// page, state, pos, sort, upcoming.
func parseVocabularyAddress(values url.Values) (vocabularyAddress, vocabularyProblem, int) {
	address := vocabularyAddress{
		Books:    vocabularyCanonicalBooks(values["book"]),
		Page:     1,
		Revision: values.Get("rev"),
	}
	page, ok := parseVocabularyPage(values.Get("page"))
	if !ok {
		return address, vocabularyPageMalformed, http.StatusBadRequest
	}
	address.Page = page
	sort, ok := parseVocabularySort(values)
	if !ok {
		return address, vocabularySortMalformed, http.StatusBadRequest
	}
	address.Sort = sort
	return address, vocabularyReady, http.StatusOK
}

// validateVocabularyBooks refuses any selected Book that is not one of the
// learner's Books in the submitted study language, including an empty or
// malformed id. The caller returns 404 "Show all Books" without reading the
// list.
func validateVocabularyBooks(address vocabularyAddress, options []domain.MyBook) (vocabularyProblem, int) {
	if len(address.Books) == 0 {
		return vocabularyReady, http.StatusOK
	}
	available := make(map[string]struct{}, len(options))
	for _, option := range options {
		available[option.Book.ID] = struct{}{}
	}
	for _, book := range address.Books {
		if _, ok := available[book]; !ok {
			return vocabularyBooksUnavailable, http.StatusNotFound
		}
	}
	return vocabularyReady, http.StatusOK
}

// vocabularyBookHasCurrentAnalysis reports whether a Book option has a current
// completed analysis in effect; one without it is listed disabled.
func vocabularyBookHasCurrentAnalysis(book domain.MyBook) bool {
	classification := book.Classification()
	return classification.AnalysisInEffect() && classification.Evidence == domain.BookAnalyzed
}

// vocabularyBookSelected reports whether a Book id is in the applied selection.
func vocabularyBookSelected(address vocabularyAddress, id string) bool {
	return slices.Contains(address.Books, id)
}

// vocabularyBooksSummary is the Book selector's summary: all Books when none
// is selected, the Book title for one, or the count for several.
func vocabularyBooksSummary(view vocabularyView) string {
	switch len(view.Address.Books) {
	case 0:
		return "All Books"
	case 1:
		if title := vocabularySelectedBookTitle(view, view.Address.Books[0]); title != "" {
			return title
		}
		return view.Address.Books[0]
	default:
		return strconv.Itoa(len(view.Address.Books)) + " Books"
	}
}

// vocabularySelectedBookTitle finds the title of the one selected Book.
func vocabularySelectedBookTitle(view vocabularyView, id string) string {
	for _, option := range view.BookOptions {
		if option.Book.ID == id {
			return option.Book.Title
		}
	}
	for _, book := range view.Page.Books {
		if book.ID == id {
			return book.Title
		}
	}
	return ""
}

// vocabularyClearBooksURL clears the Book selection, resets the page and drops
// the stale revision and any Coming up filter that depends on one Book, while
// keeping the other applied parameters.
func vocabularyClearBooksURL(view vocabularyView) string {
	values := vocabularyAddressValues(view.Address)
	values.Del("book")
	values.Del("page")
	values.Del("rev")
	values.Del("upcoming")
	return vocabularyURLFromValues(view.Language, values)
}

// vocabularyInput is one hidden input value rendered in a Vocabulary form.
type vocabularyInput struct {
	Name  string
	Value string
}

// vocabularyAddressFormInputs lists an address's query parameters as hidden
// inputs, omitting the named keys. The selector omits book, page, rev and
// upcoming so changing Books starts at page 1 and drops the Coming up filter.
func vocabularyAddressFormInputs(address vocabularyAddress, omit ...string) []vocabularyInput {
	values := vocabularyAddressValues(address)
	for _, key := range omit {
		values.Del(key)
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var inputs []vocabularyInput
	for _, key := range keys {
		for _, value := range values[key] {
			inputs = append(inputs, vocabularyInput{Name: key, Value: value})
		}
	}
	return inputs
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
	RequestedSort string
	// BookOptions are the learner's Books in this language for the selector,
	// including Books without a current completed analysis.
	BookOptions []domain.MyBook
	Query       domain.VocabularyBrowseQuery
	Page        domain.VocabularyBrowsePage
	Rows        []vocabularyRow
	Problem     vocabularyProblem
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
	return "Every word in your " + englishLanguageName(studyLanguage) + " books."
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
// reports the HTTP status the page must carry. It always names a sort because
// the read defaults an empty sort to lemma order.
func (h *Handler) loadVocabularyView(ctx context.Context, r *http.Request, owner, language string) (vocabularyView, int) {
	values := r.URL.Query()
	view := vocabularyView{Language: language, RequestedPage: values.Get("page"), RequestedSort: requestedVocabularySort(values)}
	address, problem, status := parseVocabularyAddress(values)
	view.Address = address
	if problem != vocabularyReady {
		view.Problem = problem
		return view, status
	}
	// The list is an interactive request, not a durable background job. Bound
	// the Book options and complete list read so an unusually broad corpus can
	// never leave the learner waiting indefinitely or turn a partial read into
	// a successful page.
	readCtx, cancel := context.WithTimeout(ctx, h.interactiveReadTimeout())
	defer cancel()
	options, err := h.services.Store.Reading.ListVocabularyBrowseBooks(readCtx, owner, language)
	if err != nil {
		log.Printf("mouseion: load Vocabulary Books: %v", err)
		if vocabularyBrowseErrorStatus(err, readCtx) == http.StatusGatewayTimeout {
			view.Problem = vocabularyTimedOut
			return view, http.StatusGatewayTimeout
		}
		view.Problem = vocabularyFailed
		return view, http.StatusInternalServerError
	}
	view.BookOptions = options
	if problem, status := validateVocabularyBooks(address, options); problem != vocabularyReady {
		view.Problem = problem
		return view, status
	}
	query := domain.VocabularyBrowseQuery{
		Language: language, Sort: vocabularyAddressSort(address), Page: address.Page, Revision: address.Revision,
		BookIDs: address.Books,
	}
	view.Query = query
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
// study language's Books, in the learner's chosen order.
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

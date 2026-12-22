package webapp

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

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
	vocabularySortMalformed  vocabularyProblem = "sort_malformed"
	vocabularyPageOutOfRange vocabularyProblem = "page_out_of_range"
)

const (
	vocabularySortOccurrences = "occurrences"
	vocabularySortBooks       = "books"
	vocabularySortLemma       = "lemma"
)

// vocabularyAddress is the canonical address state of the Corpus Vocabulary
// view. Later tickets extend this one struct and its parser and builder with
// the filters (book, q, state, pos), sort, and upcoming rather than adding a
// second parser or link builder. Row is the optional row focus a row action or
// Concordance return restores.
type vocabularyAddress struct {
	Page     int
	Revision string
	Row      string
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
	if address.Row != "" {
		values.Set("row", address.Row)
	}
	if address.Sort != "" && address.Sort != vocabularySortOccurrences {
		values.Set("sort", address.Sort)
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
	address := vocabularyAddress{Page: 1, Revision: values.Get("rev"), Row: values.Get("row")}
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

// vocabularyQuery is the Browse query a Vocabulary address reads. Later
// tickets extend it here with the filters, sort and Coming up, so the page
// check and paging read the same query as the view.
func vocabularyQuery(language string, address vocabularyAddress) domain.VocabularyBrowseQuery {
	return domain.VocabularyBrowseQuery{
		Language: language, Sort: vocabularyAddressSort(address), Page: address.Page, Revision: address.Revision,
	}
}

// vocabularyPageURL is another page of the same Vocabulary list at the loaded
// evidence revision. It drops any row focus, as Book detail's pager does.
func vocabularyPageURL(page int, view vocabularyView) string {
	address := view.Address
	address.Page = page
	address.Revision = view.Page.CorpusRevision
	address.Row = ""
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
	Language string
	Address  vocabularyAddress
	// RequestedPage is the raw page query value, for a malformed-link
	// explanation.
	RequestedPage string
	RequestedSort string
	Query         domain.VocabularyBrowseQuery
	Page          domain.VocabularyBrowsePage
	Rows          []vocabularyRow
	Problem       vocabularyProblem
	// Notice and Offer are the Mark or Unmark batch receipt the redirect
	// named: the notice as success feedback and, while the batch is undoable,
	// its Undo form. They render in every view state so Undo is never lost.
	Notice string
	Offer  *bookKnownMarkOffer
	// FocusRow is the row a row action or Concordance return asks to focus,
	// and FocusRowFound reports whether the loaded page still has it. A
	// missing row focuses the results heading instead.
	FocusRow      string
	FocusRowFound bool
}

// vocabularyRow is one word in the Vocabulary list with its Study state.
type vocabularyRow struct {
	domain.VocabularyBrowseRow
	State bookWordState
}

// restoreLabel names the word on its Restore control, with its part of speech
// so homographs stay apart.
func (v vocabularyView) restoreLabel(row domain.VocabularyBrowseRow) string {
	return vocabularyRowRestoreLabel(v.Language, row)
}

// markKnownLabel names the word on its Mark as known for recognition control,
// with its part of speech so homographs stay apart.
func (v vocabularyView) markKnownLabel(row domain.VocabularyBrowseRow) string {
	return vocabularyRowMarkKnownLabel(v.Language, row)
}

// unmarkLabel names the word on its Unmark control, with its part of speech so
// homographs stay apart.
func (v vocabularyView) unmarkLabel(row domain.VocabularyBrowseRow) string {
	return vocabularyRowUnmarkLabel(v.Language, row)
}

// markKnownBack is the Vocabulary address at its current filters, page and
// loaded evidence revision, focusing the row the action came from. Restore's
// return_to uses the same address.
func (v vocabularyView) markKnownBack(row domain.VocabularyBrowseRow) string {
	address := v.Address
	address.Revision = v.Page.CorpusRevision
	address.Row = browseRowKey(row.UPOS, row.CanonicalLemma, row.LexicalDiscriminator)
	return vocabularyURL(v.Language, address)
}

// FocusRowMissing is true only when an action or return named a row the page
// lacks.
func (v vocabularyView) FocusRowMissing() bool {
	return v.FocusRow != "" && !v.FocusRowFound
}

// vocabularyHeadingFocused gives the results heading focus when the row a
// learner came from is gone. A found row focuses that row instead.
func vocabularyHeadingFocused(view vocabularyView) bool {
	return view.FocusRowMissing()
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
	view.Query = vocabularyQuery(language, address)
	if problem != vocabularyReady {
		view.Problem = problem
		return view, status
	}
	page, problem, status := h.loadVocabularyAddress(ctx, owner, language, address)
	view.Page = page
	if problem != vocabularyReady {
		view.Problem = problem
		return view, status
	}
	if problem, status := vocabularyPageCheck(address, page); problem != vocabularyReady {
		view.Problem = problem
		return view, status
	}
	view.Rows = make([]vocabularyRow, 0, len(page.Rows))
	for _, row := range page.Rows {
		view.Rows = append(view.Rows, vocabularyRow{VocabularyBrowseRow: row, State: bookWordStateOf(row)})
	}
	view.FocusRow = address.Row
	view.FocusRowFound = bookWordsHasRow(page.Rows, view.FocusRow)
	return view, http.StatusOK
}

// loadVocabularyAddress reads the Vocabulary page the parsed address names.
// The page check and the view read through it, so a later filter, Book
// validation or sort extends one read.
func (h *Handler) loadVocabularyAddress(ctx context.Context, owner, language string, address vocabularyAddress) (domain.VocabularyBrowsePage, vocabularyProblem, int) {
	readCtx, cancel := context.WithTimeout(ctx, h.interactiveReadTimeout())
	defer cancel()
	page, err := h.services.Store.Reading.ListVocabularyBrowsePage(readCtx, owner, language, vocabularyQuery(language, address))
	if err != nil {
		log.Printf("mouseion: load Vocabulary list: %v", err)
		if vocabularyBrowseErrorStatus(err, readCtx) == http.StatusGatewayTimeout {
			return domain.VocabularyBrowsePage{}, vocabularyTimedOut, http.StatusGatewayTimeout
		}
		return domain.VocabularyBrowsePage{}, vocabularyFailed, http.StatusInternalServerError
	}
	return page, vocabularyReady, http.StatusOK
}

// corpusVocabularyPage serves the Corpus Vocabulary view: every word in the
// study language's Books, in the learner's chosen order.
func (h *Handler) corpusVocabularyPage(w http.ResponseWriter, r *http.Request) {
	owner := user(r)
	language, _ := activeStudyLanguageForContext(r.Context())
	view, status := h.loadVocabularyView(r.Context(), r, owner.ID, language)
	h.loadVocabularyKnownMarkReceipt(r, owner.ID, language, &view)
	renderStatus(w, r, status, VocabularyListPageView(owner, h.csrf(w, r), view))
}

// vocabularyBack is the Vocabulary page's current address without the
// one-time notice, batch or error parameters, so Undo returns to the list as
// it was shown.
func vocabularyBack(r *http.Request, language string) string {
	query := r.URL.Query()
	query.Del(knownBatchParam)
	query.Del("message")
	query.Del("error")
	back := studyLanguagePath(pageKindVocabulary, language)
	if encoded := query.Encode(); encoded != "" {
		back += "?" + encoded
	}
	return back
}

// loadVocabularyKnownMarkReceipt adds the one-time notice and Undo offer the
// redirect named to the Vocabulary page. A notice that came with a batch is
// shown only while the batch's receipt is valid; an unknown, foreign or
// no-longer-undoable batch shows no notice, no Undo and no error. A failed
// offer read is logged and offers no Undo: it never hides the page or its own
// error status.
func (h *Handler) loadVocabularyKnownMarkReceipt(r *http.Request, owner, language string, view *vocabularyView) {
	query := r.URL.Query()
	offer, offered, err := h.loadKnownMarkOffer(r.Context(), owner, query.Get(knownBatchParam), language)
	if err != nil {
		log.Printf("mouseion: read Vocabulary Undo offer: %v", err)
		return
	}
	view.Notice = knownMarkReceiptNotice(query, offered)
	if offered {
		offer.Back = vocabularyBack(r, language)
		view.Offer = &offer
		if view.Notice == "" {
			view.Notice = offer.Notice
		}
	}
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

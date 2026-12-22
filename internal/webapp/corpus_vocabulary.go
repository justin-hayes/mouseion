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
	vocabularyReady          vocabularyProblem = ""
	vocabularyFailed         vocabularyProblem = "failed"
	vocabularyTimedOut       vocabularyProblem = "timed_out"
	vocabularyChanged        vocabularyProblem = "changed"
	vocabularyPageMalformed  vocabularyProblem = "page_malformed"
	vocabularySortMalformed  vocabularyProblem = "sort_malformed"
	vocabularyPageOutOfRange vocabularyProblem = "page_out_of_range"
	vocabularyStateMalformed vocabularyProblem = "state_malformed"
	vocabularyPOSMalformed   vocabularyProblem = "pos_malformed"
)

// vocabularyPOSOrder is the canonical order of the Vocabulary part-of-speech
// filter values; all four together mean no part-of-speech filter.
var vocabularyPOSOrder = []string{"NOUN", "VERB", "ADJ", "ADV"}

func vocabularyUPOSAllowed(value string) bool {
	return slices.Contains(vocabularyPOSOrder, value)
}

// canonicalVocabularyUPOS keeps valid parts of speech in canonical order,
// dropping duplicates; all four mean no filter.
func canonicalVocabularyUPOS(values []string) []string {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if vocabularyUPOSAllowed(value) {
			seen[value] = true
		}
	}
	result := make([]string, 0, len(vocabularyPOSOrder))
	for _, upos := range vocabularyPOSOrder {
		if seen[upos] {
			result = append(result, upos)
		}
	}
	if len(result) == 0 || len(result) == len(vocabularyPOSOrder) {
		return nil
	}
	return result
}

const (
	vocabularySortOccurrences = "occurrences"
	vocabularySortBooks       = "books"
	vocabularySortLemma       = "lemma"
)

// vocabularyAddress is the canonical address state of the Corpus Vocabulary
// view. Later tickets extend this one struct and its parser and builder with
// the Book selection, upcoming, and row focus rather than adding a second
// parser or link builder.
type vocabularyAddress struct {
	Page     int
	Revision string
	Prefix   string
	State    string
	POS      []string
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
	if prefix := strings.TrimSpace(address.Prefix); prefix != "" {
		values.Set("q", prefix)
	}
	if address.State != "" {
		values.Set("state", address.State)
	}
	for _, upos := range canonicalVocabularyUPOS(address.POS) {
		values.Add("pos", upos)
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

// parseVocabularyPageQuery reads the single-valued page parameter.
func parseVocabularyPageQuery(values url.Values) (int, bool) {
	if len(values["page"]) > 1 {
		return 1, false
	}
	return parseVocabularyPage(values.Get("page"))
}

// parseVocabularyStateQuery reads the exact Study state filter value.
func parseVocabularyStateQuery(values url.Values) (string, bool) {
	if len(values["state"]) > 1 {
		return "", false
	}
	state, ok := bookWordStateFilterOf(values.Get("state"))
	if !ok {
		return "", false
	}
	return string(state), true
}

// parseVocabularyPOSQuery reads the repeatable part-of-speech filter values.
// Every submitted value must be one of the four exact values; duplicates drop
// and all four together mean no filter.
func parseVocabularyPOSQuery(values url.Values) ([]string, bool) {
	raw, present := values["pos"]
	if !present {
		return nil, true
	}
	if len(raw) == 0 {
		return nil, false
	}
	for _, value := range raw {
		if !vocabularyUPOSAllowed(value) {
			return nil, false
		}
	}
	return canonicalVocabularyUPOS(raw), true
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
// validates only syntax here; evidence checks happen after the read. Syntax
// checks run in the order decisions.md fixes: page, state, pos, sort,
// upcoming. Valid other fields stay in the returned address so recovery links
// keep them beside the offending parameter.
func parseVocabularyAddress(values url.Values) (vocabularyAddress, vocabularyProblem, int) {
	address := vocabularyAddress{
		Page: 1, Revision: values.Get("rev"), Prefix: strings.TrimSpace(values.Get("q")),
	}
	page, pageOK := parseVocabularyPageQuery(values)
	if pageOK {
		address.Page = page
	}
	state, stateOK := parseVocabularyStateQuery(values)
	if stateOK {
		address.State = state
	}
	pos, posOK := parseVocabularyPOSQuery(values)
	if posOK {
		address.POS = pos
	}
	sort, sortOK := parseVocabularySort(values)
	if sortOK {
		address.Sort = sort
	}
	switch {
	case !pageOK:
		return address, vocabularyPageMalformed, http.StatusBadRequest
	case !stateOK:
		return address, vocabularyStateMalformed, http.StatusBadRequest
	case !posOK:
		return address, vocabularyPOSMalformed, http.StatusBadRequest
	case !sortOK:
		return address, vocabularySortMalformed, http.StatusBadRequest
	}
	return address, vocabularyReady, http.StatusOK
}

// vocabularyQueryText is the raw submitted value(s) of one parameter, shown in
// a malformed-link explanation.
func vocabularyQueryText(values url.Values, key string) string {
	return strings.Join(values[key], ", ")
}

// vocabularyInvalidPOSQueryText names only the submitted part-of-speech
// values that are not valid, so a mixed list explains its offending value
// without calling a valid sibling invalid too.
func vocabularyInvalidPOSQueryText(values url.Values) string {
	invalid := make([]string, 0, len(values["pos"]))
	for _, value := range values["pos"] {
		if !vocabularyUPOSAllowed(value) {
			invalid = append(invalid, value)
		}
	}
	return strings.Join(invalid, ", ")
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

// vocabularyAllStatesURL drops only the Study state filter, resets the page and
// drops the revision, keeping every other filter.
func vocabularyAllStatesURL(view vocabularyView) string {
	address := view.Address
	address.State = ""
	address.Page = 1
	address.Revision = ""
	return vocabularyURL(view.Language, address)
}

// vocabularyAllPOSURL drops only the part-of-speech filter, resets the page and
// drops the revision, keeping every other filter.
func vocabularyAllPOSURL(view vocabularyView) string {
	address := view.Address
	address.POS = nil
	address.Page = 1
	address.Revision = ""
	return vocabularyURL(view.Language, address)
}

// vocabularyPOSSelected reports whether a part-of-speech checkbox is checked.
func vocabularyPOSSelected(address vocabularyAddress, upos string) bool {
	return slices.Contains(canonicalVocabularyUPOS(address.POS), upos)
}

// vocabularyFilterCarry keeps the other views' parameters in the Vocabulary
// filter form, except the form's own filters, page and revision. Later tickets
// add sort, Book selection and Coming up to the address and they are carried
// automatically.
func vocabularyFilterCarry(address vocabularyAddress) url.Values {
	values := vocabularyAddressValues(address)
	for _, own := range []string{"page", "pos", "q", "rev", "state"} {
		values.Del(own)
	}
	return values
}

// vocabularyClearFiltersURL drops the filters, resets the page and revision,
// and keeps the selected Books and sort that later tickets add.
func vocabularyClearFiltersURL(view vocabularyView) string {
	address := view.Address
	address.Prefix = ""
	address.State = ""
	address.POS = nil
	address.Page = 1
	address.Revision = ""
	return vocabularyURL(view.Language, address)
}

// vocabularyView is the state of the Corpus Vocabulary page.
type vocabularyView struct {
	Language       string
	Address        vocabularyAddress
	RequestedPage  string
	RequestedState string
	RequestedPOS   string
	RequestedSort  string
	Query          domain.VocabularyBrowseQuery
	Page           domain.VocabularyBrowsePage
	Rows           []vocabularyRow
	Problem        vocabularyProblem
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

// vocabularySummary is the results heading: how many words the list holds,
// then each applied filter in the order parts of speech, Study state, prefix.
func vocabularySummary(view vocabularyView) string {
	noun := "words"
	if view.Page.Total == 1 {
		noun = "word"
	}
	summary := readingCoverageCount(view.Page.Total) + " " + noun
	if view.Language != "" {
		summary += " in your " + englishLanguageName(view.Language) + " books"
	}
	if pos := canonicalVocabularyUPOS(view.Address.POS); len(pos) > 0 {
		names := make([]string, 0, len(pos))
		for _, upos := range pos {
			names = append(names, concordancePartOfSpeechName(domain.UPOS(upos)))
		}
		summary += " · " + strings.Join(names, ", ")
	}
	if view.Address.State != "" {
		summary += " · " + bookWordStateLabel(view.Address.State)
	}
	if prefix := strings.TrimSpace(view.Address.Prefix); prefix != "" {
		summary += " · starting with “" + prefix + "”"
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
	view := vocabularyView{
		Language:       language,
		RequestedPage:  vocabularyQueryText(values, "page"),
		RequestedState: vocabularyQueryText(values, "state"),
		RequestedPOS:   vocabularyInvalidPOSQueryText(values),
		RequestedSort:  requestedVocabularySort(values),
	}
	address, problem, status := parseVocabularyAddress(values)
	view.Address = address
	if problem != vocabularyReady {
		view.Problem = problem
		return view, status
	}
	query := domain.VocabularyBrowseQuery{
		Language: language, Prefix: address.Prefix, StudyState: domain.VocabularyStudyState(address.State),
		UPOS: address.POS, Sort: vocabularyAddressSort(address), Page: address.Page, Revision: address.Revision,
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

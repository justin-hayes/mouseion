package webapp

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// VocabularyBooksStore returns the learner's Books in one study language for
// the Vocabulary Book selector and the back-check of a Vocabulary known-mark
// submission, including Books without a current completed analysis, ordered
// case-insensitively by title and then Book id.
type VocabularyBooksStore interface {
	ListVocabularyBrowseBooks(context.Context, string, string) ([]domain.MyBook, error)
}

// vocabularyProblem names why the Corpus Vocabulary view could not show its
// list. A problem is never rendered as an empty or partial result.
type vocabularyProblem string

const (
	vocabularyReady             vocabularyProblem = ""
	vocabularyFailed            vocabularyProblem = "failed"
	vocabularyTimedOut          vocabularyProblem = "timed_out"
	vocabularyChanged           vocabularyProblem = "changed"
	vocabularyPageMalformed     vocabularyProblem = "page_malformed"
	vocabularyStateMalformed    vocabularyProblem = "state_malformed"
	vocabularyPOSMalformed      vocabularyProblem = "pos_malformed"
	vocabularySortMalformed     vocabularyProblem = "sort_malformed"
	vocabularyUpcomingMalformed vocabularyProblem = "upcoming_malformed"
	vocabularyPageOutOfRange    vocabularyProblem = "page_out_of_range"
	vocabularyBooksUnavailable  vocabularyProblem = "books_unavailable"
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
// the filters (q, state, pos), Book selection, sort, upcoming, the Vocabulary
// origin and row focus rather than adding a second parser or link builder.
// Row is the optional row focus a row action or Concordance return restores.
type vocabularyAddress struct {
	Books    []string
	Page     int
	Revision string
	Row      string
	Prefix   string
	State    string
	POS      []string
	// Sort is the chosen order: books or lemma; empty is the default
	// occurrences order and stays out of built links. While Upcoming is on it
	// is kept as the dormant order so turning Coming up off restores it.
	Sort string
	// Upcoming keeps only the selected Book's words coming up in its
	// Upcoming text and replaces the sort while it is on.
	Upcoming bool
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
	if address.Row != "" {
		values.Set("row", address.Row)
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
	if address.Upcoming {
		values.Set("upcoming", "1")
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
	state, ok := studyStateFilterOf(values.Get("state"))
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

// parseVocabularyUpcoming reads the single-valued upcoming parameter: only
// exactly "1" is valid. Any other value, a repeated value or a missing value
// is malformed.
func parseVocabularyUpcoming(values url.Values) (bool, bool) {
	raw, present := values["upcoming"]
	if !present {
		return false, true
	}
	if len(raw) != 1 || raw[0] != "1" {
		return false, false
	}
	return true, true
}

// parseVocabularyAddress reads the Vocabulary address from the query. It
// validates only syntax here; evidence checks happen after the read. Syntax
// checks run in the order decisions.md fixes: page, state, pos, sort,
// upcoming. Valid other fields stay in the returned address so recovery links
// keep them beside the offending parameter. A valid sort is ignored while
// upcoming=1.
func parseVocabularyAddress(values url.Values) (vocabularyAddress, vocabularyProblem, int) {
	address := vocabularyAddress{
		Books:    vocabularyCanonicalBooks(values["book"]),
		Page:     1,
		Revision: values.Get("rev"),
		Row:      values.Get("row"),
		Prefix:   strings.TrimSpace(values.Get("q")),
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
	upcoming, upcomingOK := parseVocabularyUpcoming(values)
	if upcomingOK {
		address.Upcoming = upcoming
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
	case !upcomingOK:
		return address, vocabularyUpcomingMalformed, http.StatusBadRequest
	}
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

// vocabularyComingUpOffered reports whether the Coming up filter may be shown:
// exactly one Book is selected and it is Started with a current completed
// analysis in effect.
func vocabularyComingUpOffered(address vocabularyAddress, options []domain.MyBook) bool {
	if len(address.Books) != 1 {
		return false
	}
	for _, option := range options {
		if option.Book.ID == address.Books[0] {
			return bookComingUpOfferOf(option) == bookComingUpOffered
		}
	}
	return false
}

// vocabularyBooksSummary is the Books control's summary: the analyzed Book
// count when none is selected (or a plain "No analyzed Books" when there are
// none), the Book title for one, or the count for several.
func vocabularyBooksSummary(view vocabularyView) string {
	switch len(view.Address.Books) {
	case 0:
		analyzed, _ := partitionVocabularyBookOptions(view.BookOptions)
		if len(analyzed) == 0 {
			return "No analyzed Books"
		}
		return fmt.Sprintf("All analyzed Books (%d)", len(analyzed))
	case 1:
		if title := vocabularySelectedBookTitle(view, view.Address.Books[0]); title != "" {
			return title
		}
		return view.Address.Books[0]
	default:
		return strconv.Itoa(len(view.Address.Books)) + " Books"
	}
}

// partitionVocabularyBookOptions splits the Book options into those with a
// current completed analysis and the rest, keeping the store's title-then-id
// order in both.
func partitionVocabularyBookOptions(options []domain.MyBook) (analyzed, unanalyzed []domain.MyBook) {
	analyzed = make([]domain.MyBook, 0, len(options))
	unanalyzed = make([]domain.MyBook, 0, len(options))
	for _, option := range options {
		if vocabularyBookHasCurrentAnalysis(option) {
			analyzed = append(analyzed, option)
		} else {
			unanalyzed = append(unanalyzed, option)
		}
	}
	return analyzed, unanalyzed
}

// vocabularyUnanalyzedBookSelected reports whether a selected Book has no
// current completed analysis, so its nested disclosure opens to show it.
func vocabularyUnanalyzedBookSelected(view vocabularyView) bool {
	for _, option := range view.BookOptions {
		if !vocabularyBookHasCurrentAnalysis(option) && vocabularyBookSelected(view.Address, option.Book.ID) {
			return true
		}
	}
	return false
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
// inputs, omitting the named keys.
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

// vocabularyQuery is the Browse query a Vocabulary address reads. Coming up
// reads through the one-Book Coming up path; every other request reads the
// selected Books with the chosen order.
func vocabularyQuery(language string, address vocabularyAddress) domain.VocabularyBrowseQuery {
	query := domain.VocabularyBrowseQuery{
		Language: language, Prefix: address.Prefix, StudyState: domain.VocabularyStudyState(address.State),
		UPOS: address.POS, BookIDs: address.Books, Sort: vocabularyAddressSort(address), Page: address.Page, Revision: address.Revision,
	}
	if address.Upcoming {
		query.Upcoming = true
		query.Sort = vocabularySortOccurrences
		if len(address.Books) == 1 {
			query.CurrentBookID = address.Books[0]
			query.ReadingBookID = address.Books[0]
		}
	}
	return query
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

// vocabularyFilterCarry keeps the parameters the Vocabulary filter form does
// not itself hold: the chosen sort and the Coming up filter. Book selection is
// carried by the Books checkboxes and the form's own q, state and pos fields
// submit themselves; page, revision and row focus start over on every submit.
func vocabularyFilterCarry(address vocabularyAddress) url.Values {
	values := vocabularyAddressValues(address)
	for _, drop := range []string{"book", "page", "pos", "q", "rev", "row", "state"} {
		values.Del(drop)
	}
	return values
}

// vocabularyClearFiltersURL drops the filters and Coming up, resets the page
// and revision, and keeps the selected Books and sort.
func vocabularyClearFiltersURL(view vocabularyView) string {
	address := view.Address
	address.Prefix = ""
	address.State = ""
	address.POS = nil
	address.Upcoming = false
	address.Page = 1
	address.Revision = ""
	return vocabularyURL(view.Language, address)
}

// vocabularyUpcomingURL turns Coming up on or off, keeping every other
// parameter and dropping the page and stale revision. A valid sort stays in
// the address but built links to an upcoming=1 view omit it, so turning it off
// restores the learner's chosen order.
func vocabularyUpcomingURL(view vocabularyView) string {
	address := view.Address
	address.Upcoming = !address.Upcoming
	address.Page = 1
	address.Revision = ""
	return vocabularyURL(view.Language, address)
}

// vocabularyUpcomingRecoveryURL drops only the offending upcoming parameter,
// resets the page and drops the revision, keeping every other valid parameter.
func vocabularyUpcomingRecoveryURL(view vocabularyView) string {
	address := view.Address
	address.Upcoming = false
	address.Page = 1
	address.Revision = ""
	return vocabularyURL(view.Language, address)
}

// vocabularyUpcomingTurnOffURL drops upcoming, page and rev from a raw
// Vocabulary query and encodes the rest. Every other parameter stays,
// including receipt parameters the canonical address builder omits, so a
// redirect off an unoffered Coming up keeps the learner's list and receipt.
func vocabularyUpcomingTurnOffURL(language string, query url.Values) string {
	kept := url.Values{}
	for key, values := range query {
		switch key {
		case "upcoming", "page", "rev":
			continue
		}
		kept[key] = append([]string(nil), values...)
	}
	return vocabularyURLFromValues(language, kept)
}

// vocabularyUpcomingChipAttributes are the Coming up chip's swap attributes,
// plus aria-current while the filter is on.
func vocabularyUpcomingChipAttributes(href string, applied bool) templ.Attributes {
	attributes := vocabularySwapAttributes(href)
	if applied {
		attributes["aria-current"] = "true"
	}
	return attributes
}

// vocabularyView is the state of the Corpus Vocabulary page.
type vocabularyView struct {
	Language string
	Address  vocabularyAddress
	// RequestedPage, RequestedState, RequestedPOS, RequestedSort and
	// RequestedUpcoming are the raw query values, for malformed-link
	// explanations.
	RequestedPage     string
	RequestedState    string
	RequestedPOS      string
	RequestedSort     string
	RequestedUpcoming string
	// BookOptions are the learner's Books in this language for the selector,
	// including Books without a current completed analysis.
	BookOptions []domain.MyBook
	// UpcomingAvailable reports whether the selected Book may offer Coming up.
	UpcomingAvailable bool
	Query             domain.VocabularyBrowseQuery
	Page              domain.VocabularyBrowsePage
	Rows              []vocabularyRow
	Problem           vocabularyProblem
	// Notice and Offer are the Mark or Unmark batch receipt the redirect
	// named: the notice as success feedback and, while the batch is undoable,
	// its Undo form. They render in every view state so Undo is never lost.
	Notice string
	Offer  *knownMarkOffer
	// FocusRow is the row a row action or Concordance return asks to focus,
	// and FocusRowFound reports whether the loaded page still has it. A
	// missing row focuses the results heading instead.
	FocusRow      string
	FocusRowFound bool
	// Redirect is the Vocabulary address to send the learner to instead of
	// rendering this view; the page handler redirects when it is set.
	Redirect string
}

// vocabularyRow is one word in the Vocabulary list with its Study state.
type vocabularyRow struct {
	domain.VocabularyBrowseRow
	State studyState
}

// restoreLabel names the word on its Restore control, with its part of speech
// so homographs stay apart.
func (v vocabularyView) restoreLabel(row domain.VocabularyBrowseRow) string {
	return vocabularyRowRestoreLabel(v.Language, row)
}

// markKnownLabel names the word on its Mark known control, keeping "for
// recognition" in the accessible name and its part of speech so homographs
// stay apart.
func (v vocabularyView) markKnownLabel(row domain.VocabularyBrowseRow) string {
	return vocabularyRowMarkKnownLabel(v.Language, row)
}

// unmarkLabel names the word on its Unmark control, with its part of speech so
// homographs stay apart.
func (v vocabularyView) unmarkLabel(row domain.VocabularyBrowseRow) string {
	return vocabularyRowUnmarkLabel(v.Language, row)
}

// selectLabel names the row's checkbox for the bulk action, with its part of
// speech so homographs stay apart.
func (v vocabularyView) selectLabel(row domain.VocabularyBrowseRow) string {
	return vocabularyRowSelectLabel(v.Language, row)
}

// rowOrigin is the Concordance origin for one word of the Vocabulary list: the
// selected Books, filters, sort, page, loaded evidence revision and row the
// learner left. Book ownership is revalidated when the learner returns.
func (v vocabularyView) rowOrigin(row domain.VocabularyBrowseRow) browseOrigin {
	page := v.Page.Page
	if page < 1 {
		page = max(v.Address.Page, 1)
	}
	return browseOrigin{
		Vocabulary: true, Language: v.Language, Books: v.Address.Books,
		Prefix: v.Address.Prefix, State: v.Address.State, POS: v.Address.POS,
		Sort: v.Address.Sort, Upcoming: v.Address.Upcoming,
		Page: page, Revision: v.Page.CorpusRevision,
		Row: browseRowKey(row.UPOS, row.CanonicalLemma, row.LexicalDiscriminator),
	}
}

// markKnownBack is the Vocabulary address at its current filters, page and
// loaded evidence revision, focusing the row the action came from. Restore's
// return_to uses the same address. A row action keeps omitting a dormant sort
// while Coming up is on, as the row action acceptance test requires.
func (v vocabularyView) markKnownBack(row domain.VocabularyBrowseRow) string {
	address := v.Address
	address.Revision = v.Page.CorpusRevision
	address.Row = browseRowKey(row.UPOS, row.CanonicalLemma, row.LexicalDiscriminator)
	if address.Upcoming {
		address.Sort = ""
	}
	return vocabularyURL(v.Language, address)
}

// bulkBack is the Vocabulary address at its current filters, page and loaded
// evidence revision, without a row focus, so a bulk action returns to the list
// the checkboxes came from (ADR 0206 §8; decisions G8). Like a row action it
// omits a dormant sort while Coming up is on.
func (v vocabularyView) bulkBack() string {
	address := v.Address
	address.Revision = v.Page.CorpusRevision
	address.Row = ""
	if address.Upcoming {
		address.Sort = ""
	}
	return vocabularyURL(v.Language, address)
}

// FocusRowMissing is true only when an action or return named a row the page
// lacks.
func (v vocabularyView) FocusRowMissing() bool {
	return v.FocusRow != "" && !v.FocusRowFound
}

// vocabularyHeadingFocused gives the results heading focus on a refined view
// (a filter, sort, Book selection, Coming up or later page), or when the row a
// learner came from is gone. A found row focuses that row instead. The server
// renders the heading's autofocus for a plain full-page request, so filtering
// focuses the heading without JavaScript too.
func vocabularyHeadingFocused(view vocabularyView) bool {
	if view.FocusRow != "" {
		return !view.FocusRowFound
	}
	return view.Filtered() || view.Address.Page > 1
}

// Filtered reports whether the Vocabulary address applies any filter, sort or
// Book selection beyond the unfiltered first page.
func (v vocabularyView) Filtered() bool {
	return v.Address.Prefix != "" || v.Address.State != "" || len(v.Address.POS) > 0 ||
		len(v.Address.Books) > 0 || v.Address.Sort != "" || v.Address.Upcoming
}

// vocabularyFocusLinkURL adds the results heading fragment to a link whose
// target carries no applied parameter, so the heading takes focus after the
// plain navigation without JavaScript. A link with a query is focused by the
// server-rendered autofocus instead.
func vocabularyFocusLinkURL(href string) string {
	if strings.Contains(href, "?") {
		return href
	}
	return href + "#vocabulary-results-heading"
}

// vocabularySubtitle says what the Vocabulary view is for, naming the study
// language in English ("German"). It is empty when the page has no language.
func vocabularySubtitle(studyLanguage string) string {
	if studyLanguage == "" {
		return ""
	}
	return "Every word in your " + englishLanguageName(studyLanguage) + " books."
}

// vocabularySummary is the results heading's visible text: how many words the
// list holds and, once it holds any, the current page out of the last.
func vocabularySummary(view vocabularyView) string {
	noun := "words"
	if view.Page.Total == 1 {
		noun = "word"
	}
	summary := readingCoverageCount(view.Page.Total) + " " + noun
	if view.Page.Total == 0 {
		return summary
	}
	page := view.Page.Page
	if page < 1 {
		page = max(view.Address.Page, 1)
	}
	return fmt.Sprintf("%s · Page %d of %d", summary, page, vocabularyBrowseLastPage(view.Page.Total))
}

// vocabularyAppliedFilters is the results heading's visually hidden text: each
// applied filter in the order coming up, parts of speech, Study state, prefix.
func vocabularyAppliedFilters(view vocabularyView) string {
	var summary strings.Builder
	if view.Address.Upcoming {
		summary.WriteString(" · coming up")
	}
	if pos := canonicalVocabularyUPOS(view.Address.POS); len(pos) > 0 {
		names := make([]string, 0, len(pos))
		for _, upos := range pos {
			names = append(names, concordancePartOfSpeechName(domain.UPOS(upos)))
		}
		summary.WriteString(" · " + strings.Join(names, ", "))
	}
	if view.Address.State != "" {
		summary.WriteString(" · " + studyStateLabel(view.Address.State))
	}
	if prefix := strings.TrimSpace(view.Address.Prefix); prefix != "" {
		summary.WriteString(" · starting with “" + prefix + "”")
	}
	return summary.String()
}

// vocabularyPagerSummary names the rows on this page, the total and the page
// position, using a single row number when the page holds one word.
func vocabularyPagerSummary(page domain.VocabularyBrowsePage) string {
	noun := "words"
	if page.Total == 1 {
		noun = "word"
	}
	pageSize := int64(domain.VocabularyBrowsePageSize)
	first := int64(page.Page-1)*pageSize + 1
	last := min(int64(page.Page)*pageSize, page.Total)
	rows := readingCoverageCount(first)
	if first != last {
		rows += "–" + readingCoverageCount(last)
	}
	return fmt.Sprintf("Showing %s of %s %s · Page %d of %d",
		rows, readingCoverageCount(page.Total), noun, page.Page, vocabularyBrowseLastPage(page.Total))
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

// firstMalformedQueryPair finds the first query pair whose key or value has
// malformed percent-encoding (or names an unescaped semicolon), so a strict
// parse failure can report and recover from the right parameter.
func firstMalformedQueryPair(rawQuery string) (key, value string) {
	for part := range strings.SplitSeq(rawQuery, "&") {
		if part == "" {
			continue
		}
		rawKey, rawValue, _ := strings.Cut(part, "=")
		key, keyErr := url.QueryUnescape(rawKey)
		value, valueErr := url.QueryUnescape(rawValue)
		if keyErr != nil || valueErr != nil || strings.Contains(part, ";") {
			if keyErr != nil {
				key = rawKey
			}
			if valueErr != nil || strings.Contains(part, ";") {
				value = rawValue
			}
			return key, value
		}
	}
	return "", rawQuery
}

// malformedVocabularyQuery maps a query string whose strict parse failed to
// the recovery state of the offending parameter. The whole query is refused
// with 400 rather than silently widening the list or erasing a selected Book.
func malformedVocabularyQuery(rawQuery string) (vocabularyProblem, string) {
	key, value := firstMalformedQueryPair(rawQuery)
	switch key {
	case "page":
		return vocabularyPageMalformed, value
	case "state":
		return vocabularyStateMalformed, value
	case "pos":
		return vocabularyPOSMalformed, value
	case "sort":
		return vocabularySortMalformed, value
	case "upcoming":
		return vocabularyUpcomingMalformed, value
	default:
		return vocabularyBooksUnavailable, ""
	}
}

// malformedVocabularyView builds the refused view for a query whose strict
// parse failed, keeping any readable valid filters in its recovery link.
func malformedVocabularyView(language, rawQuery string, values url.Values) (vocabularyView, int) {
	address, _, _ := parseVocabularyAddress(values)
	view := vocabularyView{Language: language, Address: address, Query: vocabularyQuery(language, address)}
	view.Problem, _ = malformedVocabularyQuery(rawQuery)
	key, value := firstMalformedQueryPair(rawQuery)
	switch key {
	case "page":
		view.RequestedPage = value
	case "state":
		view.RequestedState = value
	case "pos":
		view.RequestedPOS = value
	case "sort":
		view.RequestedSort = value
	case "upcoming":
		view.RequestedUpcoming = value
	}
	return view, http.StatusBadRequest
}

// loadVocabularyView reads one page of the all-Books Vocabulary list and
// reports the HTTP status the page must carry. It always names a sort because
// the read defaults an empty sort to lemma order.
func (h *Handler) loadVocabularyView(ctx context.Context, r *http.Request, owner, language string) (vocabularyView, int) {
	values, queryErr := url.ParseQuery(r.URL.RawQuery)
	if queryErr != nil {
		return malformedVocabularyView(language, r.URL.RawQuery, values)
	}
	view := vocabularyView{Language: language}
	view.RequestedPage = vocabularyQueryText(values, "page")
	view.RequestedState = vocabularyQueryText(values, "state")
	view.RequestedPOS = vocabularyInvalidPOSQueryText(values)
	view.RequestedSort = requestedVocabularySort(values)
	view.RequestedUpcoming = upcomingQueryValue(values)
	address, problem, status := parseVocabularyAddress(values)
	view.Address = address
	view.Query = vocabularyQuery(language, address)
	if problem != vocabularyReady {
		view.Problem = problem
		return view, status
	}
	// The list is an interactive request, not a durable background job. Bound
	// the Book options read so an unusually broad corpus can never leave the
	// learner waiting indefinitely or turn a partial read into a successful
	// page.
	readCtx, cancel := context.WithTimeout(ctx, h.interactiveReadTimeout())
	defer cancel()
	options, err := h.services.Store.VocabularyBooks.ListVocabularyBrowseBooks(readCtx, owner, language)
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
	view.UpcomingAvailable = vocabularyComingUpOffered(address, options)
	if address.Upcoming && !view.UpcomingAvailable {
		view.Redirect = vocabularyUpcomingTurnOffURL(language, values)
		return view, http.StatusSeeOther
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
		view.Rows = append(view.Rows, vocabularyRow{VocabularyBrowseRow: row, State: studyStateOf(row)})
	}
	view.FocusRow = address.Row
	view.FocusRowFound = browseRowsContainRow(page.Rows, view.FocusRow)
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
	receiptRequest := r
	if view.Redirect != "" {
		if !isPartialHTMXRequest(r) {
			path, query, _ := strings.Cut(view.Redirect, "?")
			redirectLocal(w, r, path, query)
			return
		}
		// Enhanced Search swaps the cleaned view in place instead of taking a
		// full Hx-Redirect navigation, and pushes the cleaned address so the
		// browser history matches the view.
		redirect := view.Redirect
		receiptRequest = r.Clone(r.Context())
		if parsed, err := url.Parse(redirect); err == nil {
			receiptRequest.URL = parsed
		}
		view, status = h.loadVocabularyView(r.Context(), receiptRequest, owner.ID, language)
		w.Header().Set("Hx-Push-Url", redirect)
	}
	h.loadVocabularyKnownMarkReceipt(receiptRequest, owner.ID, language, &view)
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

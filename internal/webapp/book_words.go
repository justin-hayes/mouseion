package webapp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
)

// bookWordsComingUpOffer reports whether a Book may offer the Coming up
// filter: it is Started and has a current completed analysis in effect.
type bookWordsComingUpOffer bool

const (
	bookWordsComingUpUnavailable bookWordsComingUpOffer = false
	bookWordsComingUpOffered     bookWordsComingUpOffer = true
)

// bookWordsProblem names why the Book detail page could not show its word list.
// A problem is never rendered as an empty or partial result.
type bookWordsProblem string

const (
	bookWordsReady             bookWordsProblem = ""
	bookWordsFailed            bookWordsProblem = "failed"
	bookWordsTimedOut          bookWordsProblem = "timed_out"
	bookWordsChanged           bookWordsProblem = "changed"
	bookWordsPageMalformed     bookWordsProblem = "page_malformed"
	bookWordsPageOutOfRange    bookWordsProblem = "page_out_of_range"
	bookWordsStateMalformed    bookWordsProblem = "state_malformed"
	bookWordsUpcomingMalformed bookWordsProblem = "upcoming_malformed"
)

// bookWordState is where a word stands in Study (ADR 0136 §3). Mature and
// Marked known are the claims of knowledge: Mature is earned by reviews and
// Marked known is the learner's own claim (ADR 0206 §1).
type bookWordState string

const (
	bookWordMature        bookWordState = "Mature"
	bookWordInStudy       bookWordState = "In study"
	bookWordNotIntroduced bookWordState = "Not yet introduced"
	bookWordDiscarded     bookWordState = "Discarded"
	bookWordMarkedKnown   bookWordState = "Marked known"
)

// bookWordRow is one word of the Book with its Study state.
type bookWordRow struct {
	domain.VocabularyBrowseRow
	State bookWordState
}

// bookKnownMarkBulkFormID is the id of the list's bulk Mark as known and Unmark
// form. Every row checkbox names it with the form attribute, so the table can
// hold the per-row forms without nesting them inside another form.
const bookKnownMarkBulkFormID = "book-known-mark-bulk"

// bookWordsView is the list of a Book's words on its detail page.
type bookWordsView struct {
	BookID   string
	Language string
	// CSRF guards the Restore, Mark as known and bulk action forms.
	CSRF   string
	Prefix string
	// State is the applied Study state filter as its query value, empty for
	// every state.
	State string
	// Upcoming is the applied Coming up filter; UpcomingAvailable reports
	// whether this Book has upcoming text and so offers the checkbox.
	Upcoming          bool
	UpcomingAvailable bool
	// RequestedUpcoming is the raw upcoming query value, for a malformed-link
	// explanation.
	RequestedUpcoming string
	Query             domain.VocabularyBrowseQuery
	Page              domain.VocabularyBrowsePage
	Rows              []bookWordRow
	Problem           bookWordsProblem
	RequestedPage     string
	// FocusRow is the row a Back to book vocabulary request asks to focus, and
	// FocusRowFound reports whether the restored page still has it. A missing row
	// gives focus to the results heading, never to a different row.
	FocusRow      string
	FocusRowFound bool
	// Carry is the other lists' parameters every link and form of the list
	// keeps.
	Carry url.Values
}

// RestoreLabel names the word on its Restore control, with its part of speech
// so homographs stay apart.
func (v bookWordsView) restoreLabel(row domain.VocabularyBrowseRow) string {
	return vocabularyRowRestoreLabel(v.Language, row)
}

// markKnownLabel names the word on its Mark as known for recognition control,
// with its part of speech so homographs stay apart.
func (v bookWordsView) markKnownLabel(row domain.VocabularyBrowseRow) string {
	return vocabularyRowMarkKnownLabel(v.Language, row)
}

// unmarkLabel names the word on its Unmark control, with its part of speech so
// homographs stay apart.
func (v bookWordsView) unmarkLabel(row domain.VocabularyBrowseRow) string {
	return vocabularyRowUnmarkLabel(v.Language, row)
}

// vocabularyRowRestoreLabel names the word on its Restore control, with its
// part of speech so homographs stay apart.
func vocabularyRowRestoreLabel(language string, row domain.VocabularyBrowseRow) string {
	label := "Restore " + vocabularyBrowseRowLemma(language, row)
	if row.UPOS != "" {
		label += " (" + concordancePartOfSpeechName(row.UPOS) + ")"
	}
	return label
}

// vocabularyRowMarkKnownLabel names the word on its Mark as known for
// recognition control, with its part of speech so homographs stay apart.
func vocabularyRowMarkKnownLabel(language string, row domain.VocabularyBrowseRow) string {
	label := "Mark as known for recognition " + vocabularyBrowseRowLemma(language, row)
	if row.UPOS != "" {
		label += " (" + concordancePartOfSpeechName(row.UPOS) + ")"
	}
	return label
}

// vocabularyRowUnmarkLabel names the word on its Unmark control, with its part
// of speech so homographs stay apart.
func vocabularyRowUnmarkLabel(language string, row domain.VocabularyBrowseRow) string {
	label := "Unmark " + vocabularyBrowseRowLemma(language, row)
	if row.UPOS != "" {
		label += " (" + concordancePartOfSpeechName(row.UPOS) + ")"
	}
	return label
}

// markKnownBack is the word list's address at its current filters, page and
// evidence revision, focusing the row the mark came from, so the response lands
// on the same list position.
func (v bookWordsView) markKnownBack(row domain.VocabularyBrowseRow) string {
	return bookWordsURL(v.BookID, v.Filter(), v.Query.Page, v.Page.CorpusRevision,
		browseRowKey(row.UPOS, row.CanonicalLemma, row.LexicalDiscriminator), v.Carry)
}

// bulkBack is the word list's address at its current filters, page, evidence
// revision and carried parameters, without a row focus, so a bulk action
// returns to the list the checkboxes came from.
func (v bookWordsView) bulkBack() string {
	return bookWordsURL(v.BookID, v.Filter(), v.Query.Page, v.Page.CorpusRevision, "", v.Carry)
}

// selectLabel names the row's checkbox for the bulk action, with its part of
// speech so homographs stay apart.
func (v bookWordsView) selectLabel(row domain.VocabularyBrowseRow) string {
	return vocabularyRowSelectLabel(v.Language, row)
}

// vocabularyRowSelectLabel names the row's checkbox for the bulk action, with
// its part of speech so homographs stay apart.
func vocabularyRowSelectLabel(language string, row domain.VocabularyBrowseRow) string {
	label := "Select " + vocabularyBrowseRowLemma(language, row)
	if row.UPOS != "" {
		label += " (" + concordancePartOfSpeechName(row.UPOS) + ")"
	}
	return label
}

// Filter is the list's applied filters.
func (v bookWordsView) Filter() bookWordsFilter {
	return bookWordsFilter{Prefix: v.Prefix, State: v.State, Upcoming: v.Upcoming}
}

// Filtered reports whether a prefix, a Study state or Coming up narrows the list.
func (v bookWordsView) Filtered() bool {
	return v.Prefix != "" || v.State != "" || v.Upcoming
}

// FocusRowMissing is true only when a restore named a row the page lacks.
func (v bookWordsView) FocusRowMissing() bool {
	return v.FocusRow != "" && !v.FocusRowFound
}

// rowOrigin is the Concordance origin for one word of the list.
func (v bookWordsView) rowOrigin(row domain.VocabularyBrowseRow) browseOrigin {
	return browseOrigin{
		BookID: v.BookID, Prefix: v.Prefix, State: v.State, Upcoming: v.Upcoming,
		Page: v.Page.Page, Revision: v.Page.CorpusRevision, Row: browseRowKey(row.UPOS, row.CanonicalLemma, row.LexicalDiscriminator),
	}
}

// bookWordStateOf is the Study state the store reports for a word of the list.
func bookWordStateOf(row domain.VocabularyBrowseRow) bookWordState {
	switch row.StudyState {
	case domain.VocabularyStudyMature:
		return bookWordMature
	case domain.VocabularyStudyInStudy:
		return bookWordInStudy
	case domain.VocabularyStudyNotIntroduced:
		return bookWordNotIntroduced
	case domain.VocabularyStudyDiscarded:
		return bookWordDiscarded
	case domain.VocabularyStudyMarkedKnown:
		return bookWordMarkedKnown
	}
	return bookWordNotIntroduced
}

// bookWordStateOption is one choice of the word list's Study state filter: its
// query value and its label.
type bookWordStateOption struct {
	Value string
	Label string
}

// bookWordStateOptions are the Study state filter's choices in the order the
// filter lists them; the empty value keeps every word.
var bookWordStateOptions = []bookWordStateOption{
	{Value: "", Label: "All states"},
	{Value: string(domain.VocabularyStudyNotIntroduced), Label: string(bookWordNotIntroduced)},
	{Value: string(domain.VocabularyStudyInStudy), Label: string(bookWordInStudy)},
	{Value: string(domain.VocabularyStudyMature), Label: string(bookWordMature)},
	{Value: string(domain.VocabularyStudyMarkedKnown), Label: string(bookWordMarkedKnown)},
	{Value: string(domain.VocabularyStudyDiscarded), Label: string(bookWordDiscarded)},
}

// bookWordStateFilterOf reads the state query value. Only an empty value or
// one of the filter's own values is valid; anything else is a malformed link,
// never silently widened to every state.
func bookWordStateFilterOf(value string) (domain.VocabularyStudyState, bool) {
	for _, option := range bookWordStateOptions {
		if option.Value == value {
			return domain.VocabularyStudyState(value), true
		}
	}
	return "", false
}

// bookWordStateLabel is the label of a valid state filter value.
func bookWordStateLabel(value string) string {
	for _, option := range bookWordStateOptions {
		if option.Value == value {
			return option.Label
		}
	}
	return value
}

// lemmaCount is the sum of the Book's Study-state word counts, the number of
// effective identities the summary describes.
func (v bookWordsView) lemmaCount() int64 {
	var total int64
	for _, count := range v.Page.StudyStateCounts {
		total += count
	}
	return total
}

// hasCurrentAnalysis reports whether the loaded page describes a Book with a
// current completed analysis.
func (v bookWordsView) hasCurrentAnalysis() bool {
	return len(v.Page.Books) > 0 && v.Page.Books[0].HasCurrentAnalysis
}

// countsAvailable reports whether the summary may show the Book's exact Study
// state counts: the read succeeded, the Book has a current completed analysis
// with words, and its counts are ready.
func (v bookWordsView) countsAvailable() bool {
	return v.Problem == bookWordsReady && v.hasCurrentAnalysis() &&
		!v.Page.BrowseCountsUpdating && !v.Page.BrowseCountsUnavailable &&
		v.Page.ScopedInventoryTotal > 0 && v.lemmaCount() > 0
}

// bookWordStateCountLabel names one Study state's count on its summary link or
// plain text ("Mature, 2 words", "In study, 1 word").
func bookWordStateCountLabel(label string, count int64) string {
	noun := "words"
	if count == 1 {
		noun = "word"
	}
	return fmt.Sprintf("%s, %s %s", label, readingCoverageCount(count), noun)
}

// bookWordStateCountURL is the Vocabulary list for this Book and one Study
// state, built by Vocabulary's address builder so it carries only book and
// state.
func bookWordStateCountURL(view bookWordsView, state string) string {
	return vocabularyURL(view.Language, vocabularyAddress{Books: []string{view.BookID}, State: state})
}

// vocabularyBrowseRowLemma is the learner-facing form of a word. An imported
// classical identity shows its citation headword, never the stored canonical
// key; every other identity shows the language-formatted lemma.
func vocabularyBrowseRowLemma(language string, row domain.VocabularyBrowseRow) string {
	if row.Headword != "" {
		return row.Headword
	}
	return lemmadisplay.Format(language, row.CanonicalLemma, row.UPOS)
}

func vocabularyBrowseErrorStatus(err error, ctx context.Context) int {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return http.StatusGatewayTimeout
	}
	return http.StatusInternalServerError
}

func vocabularyBrowseLastPage(total int64) int {
	pageSize := int64(domain.VocabularyBrowsePageSize)
	return int((total + pageSize - 1) / pageSize)
}

// bookWordsComingUpOfferOf reports whether a Book has Upcoming text a learner
// can filter its word list to: it is Started and has a current completed
// analysis in effect. A newer queued, running or failed run leaves the published
// analysis in effect, so the Book keeps its Upcoming text.
func bookWordsComingUpOfferOf(book domain.MyBook) bookWordsComingUpOffer {
	classification := book.Classification()
	if book.ReadingBucket == domain.ReadingBucketStarted && classification.AnalysisInEffect() && classification.Evidence == domain.BookAnalyzed {
		return bookWordsComingUpOffered
	}
	return bookWordsComingUpUnavailable
}

// upcomingQueryValue is the raw upcoming query value shown in a malformed-link
// explanation; repeated values are joined so none is hidden.
func upcomingQueryValue(values url.Values) string {
	return strings.Join(values["upcoming"], ", ")
}

// loadBookWords reads the complete word list of one Book with each word's Study
// state and reports the HTTP status the page must carry. A stale evidence
// revision or a page outside the result is refused with an explanation instead
// of silently clamping or falling back.
func (h *Handler) loadBookWords(ctx context.Context, r *http.Request, owner, language, bookID string, comingUp bookWordsComingUpOffer) (bookWordsView, int) {
	values := r.URL.Query()
	view, problem, status := parseBookWordsRequest(values, language, bookID, comingUp)
	if problem != bookWordsReady {
		view.Problem = problem
		return view, status
	}
	// The list is an interactive request, not a durable background job. Bound the
	// complete read so an unusually broad corpus can never leave the learner
	// waiting indefinitely or turn a partial read into a successful page.
	readCtx, cancel := context.WithTimeout(ctx, h.interactiveReadTimeout())
	defer cancel()
	page, problem, status := h.loadBookWordsPage(readCtx, owner, language, view.Query)
	view.Page = page
	if problem != bookWordsReady {
		view.Problem = problem
		return view, status
	}
	if problem, status = bookWordsPageCheck(view.Query, page); problem != bookWordsReady {
		view.Problem = problem
		return view, status
	}
	view.Rows = make([]bookWordRow, 0, len(page.Rows))
	for _, row := range page.Rows {
		view.Rows = append(view.Rows, bookWordRow{VocabularyBrowseRow: row, State: bookWordStateOf(row)})
	}
	view.FocusRow = values.Get("row")
	view.FocusRowFound = bookWordsHasRow(page.Rows, view.FocusRow)
	return view, http.StatusOK
}

// parseBookWordsRequest builds the word-list request from the page query and
// rejects a malformed page number or Coming up value.
func parseBookWordsRequest(values url.Values, language, bookID string, comingUp bookWordsComingUpOffer) (bookWordsView, bookWordsProblem, int) {
	view := bookWordsView{BookID: bookID, Language: language, Prefix: values.Get("q"), State: values.Get("state"), RequestedPage: values.Get("page"), UpcomingAvailable: comingUp == bookWordsComingUpOffered}
	state, ok := bookWordStateFilterOf(view.State)
	upcomingValues, upcomingPresent := values["upcoming"]
	upcomingValid := upcomingPresent && len(upcomingValues) == 1 && upcomingValues[0] == "1"
	view.RequestedUpcoming = upcomingQueryValue(values)
	view.Upcoming = upcomingValid && view.UpcomingAvailable
	view.Query = domain.VocabularyBrowseQuery{
		Language: language, Prefix: view.Prefix, CurrentBookID: bookID, ReadingBookID: bookID,
		// The list is the Book's complete identity set in frequency order; the
		// learner may narrow it to one Study state or the words coming up.
		Sort: "occurrences", Page: 1, Revision: values.Get("rev"), StudyState: state, Upcoming: view.Upcoming,
	}
	if !ok {
		return view, bookWordsStateMalformed, http.StatusBadRequest
	}
	if upcomingPresent && !view.Upcoming {
		return view, bookWordsUpcomingMalformed, http.StatusBadRequest
	}
	if view.RequestedPage != "" {
		page, err := strconv.Atoi(view.RequestedPage)
		if err != nil || page < 1 {
			return view, bookWordsPageMalformed, http.StatusBadRequest
		}
		view.Query.Page = page
	}
	return view, bookWordsReady, http.StatusOK
}

// loadBookWordsPage reads the Book's page and reports why it failed: a timeout
// is a gateway timeout, any other failure is a server error.
func (h *Handler) loadBookWordsPage(ctx context.Context, owner, language string, query domain.VocabularyBrowseQuery) (domain.VocabularyBrowsePage, bookWordsProblem, int) {
	page, err := h.services.Store.Reading.ListVocabularyBrowsePage(ctx, owner, language, query)
	if err != nil {
		log.Printf("mouseion: load Book words: %v", err)
		if vocabularyBrowseErrorStatus(err, ctx) == http.StatusGatewayTimeout {
			return domain.VocabularyBrowsePage{}, bookWordsTimedOut, http.StatusGatewayTimeout
		}
		return domain.VocabularyBrowsePage{}, bookWordsFailed, http.StatusInternalServerError
	}
	page.CurrentBookID, page.ReadingBookID, page.Language = query.CurrentBookID, query.CurrentBookID, language
	return page, bookWordsReady, http.StatusOK
}

// bookWordsPageCheck refuses a page whose evidence changed or whose number the
// loaded result no longer contains.
func bookWordsPageCheck(query domain.VocabularyBrowseQuery, page domain.VocabularyBrowsePage) (bookWordsProblem, int) {
	if query.Revision != "" && query.Revision != page.CorpusRevision {
		return bookWordsChanged, http.StatusConflict
	}
	if query.Page > 1 && query.Page > vocabularyBrowseLastPage(page.Total) && !page.BrowseCountsUpdating && !page.BrowseCountsUnavailable {
		return bookWordsPageOutOfRange, http.StatusNotFound
	}
	return bookWordsReady, http.StatusOK
}

// bookWordsHasRow reports whether the page still contains the row a Back to
// book vocabulary request named.
func bookWordsHasRow(rows []domain.VocabularyBrowseRow, focusRow string) bool {
	if focusRow == "" {
		return false
	}
	for _, row := range rows {
		if browseRowKey(row.UPOS, row.CanonicalLemma, row.LexicalDiscriminator) == focusRow {
			return true
		}
	}
	return false
}

// bookDetailURL is a Book's detail page. It is Book-addressed (ADR 0131): the
// page runs in the Book's own study language.
func bookDetailURL(bookID string) string {
	return "/books/" + url.PathEscape(bookID)
}

// bookAnalysisExportURL is the CoNLL-U download of a Book's published analysis.
func bookAnalysisExportURL(bookID string) string {
	return bookDetailURL(bookID) + "/analysis.conllu"
}

// bookActionRedirect answers a Book action with its message or error. A form
// posted from the Book's own detail page names it in return_to and returns
// there; a word-list action names its list position in back; any other form
// returns to Reading, so neither field is an open redirect. An existing query
// on the target is kept, with the message replacing one of the same name.
func bookActionRedirect(w http.ResponseWriter, r *http.Request, bookID, key, text string) {
	bookActionRedirectWith(w, r, bookID, url.Values{key: {text}})
}

// bookActionRedirectWith is bookActionRedirect with every value in added kept
// in the target's query, replacing one of the same name.
func bookActionRedirectWith(w http.ResponseWriter, r *http.Request, bookID string, added url.Values) {
	redirectWithQuery(w, r, bookActionPath(r, bookID), added)
}

// redirectWithQuery answers with a redirect to a local list address, keeping
// its query and fragment and adding or replacing the named query values.
func redirectWithQuery(w http.ResponseWriter, r *http.Request, location string, added url.Values) {
	parsed, err := url.Parse(location)
	if err != nil {
		redirect(w, r, location+"?"+added.Encode())
		return
	}
	query := parsed.Query()
	for key, values := range added {
		for _, value := range values {
			query.Set(key, value)
		}
	}
	parsed.RawQuery = query.Encode()
	redirect(w, r, parsed.String())
}

// bookActionPath is where a Book action returns: the Book detail word list
// named in back, the Vocabulary or held page it names, the Book's detail page
// or Activity when the form came from it, otherwise Reading.
func bookActionPath(r *http.Request, bookID string) string {
	rawBack := r.FormValue("back")
	if back, ok := safeBookDetailBack(rawBack); ok {
		return back
	}
	if back, ok := safeVocabularyBack(rawBack, r.FormValue("language")); ok {
		return back
	}
	if back, ok := safeCorpusKnownMarkBack(rawBack, r.FormValue("language")); ok {
		return back
	}
	if returnTo := r.FormValue("return_to"); returnTo == activityPath || (bookID != "" && returnTo == bookDetailURL(bookID)) {
		return returnTo
	}
	return readingPagePath(r.Context())
}

// safeBookDetailBack reads a Book detail word-list address: a local /books/{id}
// path with an optional query and nothing else, so a back field is never an
// open redirect or a link to another page.
func safeBookDetailBack(raw string) (string, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.User != nil || parsed.Fragment != "" {
		return "", false
	}
	id, ok := strings.CutPrefix(parsed.Path, "/books/")
	if !ok || id == "" || strings.ContainsAny(id, "/?#\\") {
		return "", false
	}
	return parsed.String(), true
}

// bookWordsFilter is the word list's applied filters: the canonical-lemma
// prefix, the Study state, empty for every state, and Coming up.
type bookWordsFilter struct {
	Prefix   string
	State    string
	Upcoming bool
}

// bookWordsURL is the Book detail page at one page of its word list under the
// filter, carrying the other lists' parameters.
func bookWordsURL(bookID string, filter bookWordsFilter, page int, revision, row string, carry url.Values) string {
	values := url.Values{}
	if filter.Prefix != "" {
		values.Set("q", filter.Prefix)
	}
	if filter.State != "" {
		values.Set("state", filter.State)
	}
	if filter.Upcoming {
		values.Set("upcoming", "1")
	}
	if revision != "" {
		values.Set("rev", revision)
	}
	if row != "" {
		values.Set("row", row)
	}
	if page > 1 {
		values.Set("page", strconv.Itoa(page))
	}
	return bookDetailAddress(bookID, values, carry, "")
}

// bookWordsUnfilteredURL is the Book's word list with every filter cleared at
// its first page.
func bookWordsUnfilteredURL(view bookWordsView) string {
	return bookWordsURL(view.BookID, bookWordsFilter{}, 1, "", "", view.Carry)
}

// bookWordsPageURL is another page of the same filtered list at the loaded
// evidence revision.
func bookWordsPageURL(page int, view bookWordsView) string {
	return bookWordsURL(cmp.Or(view.Page.CurrentBookID, view.BookID), view.Filter(), page, view.Page.CorpusRevision, "", view.Carry)
}

// bookWordsRefreshURL re-checks count readiness for the same filter and page.
// It is a plain link: it never requeues work.
func bookWordsRefreshURL(view bookWordsView) string {
	return bookWordsURL(view.BookID, view.Filter(), view.Query.Page, "", "", view.Carry)
}

// bookWordsClearPrefixURL drops only the prefix.
func bookWordsClearPrefixURL(view bookWordsView) string {
	return bookWordsURL(view.BookID, bookWordsFilter{State: view.State, Upcoming: view.Upcoming}, 1, "", "", view.Carry)
}

// bookWordsAllStatesURL drops only the Study state filter.
func bookWordsAllStatesURL(view bookWordsView) string {
	return bookWordsURL(view.BookID, bookWordsFilter{Prefix: view.Prefix, Upcoming: view.Upcoming}, 1, "", "", view.Carry)
}

// bookWordsFirstPageURL restarts the list at its first page, dropping any stale
// revision or page.
func bookWordsFirstPageURL(view bookWordsView) string {
	return bookWordsURL(view.BookID, view.Filter(), 1, "", "", view.Carry)
}

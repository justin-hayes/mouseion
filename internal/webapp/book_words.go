package webapp

import (
	"context"
	"errors"
	"fmt"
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

// bookWordsProblem names why the Book detail page could not show its word
// summary. A problem is never rendered as an empty or partial result.
type bookWordsProblem string

const (
	bookWordsReady    bookWordsProblem = ""
	bookWordsFailed   bookWordsProblem = "failed"
	bookWordsTimedOut bookWordsProblem = "timed_out"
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

// bookKnownMarkBulkFormID is the id of the list's bulk Mark as known and Unmark
// form. Every row checkbox names it with the form attribute, so the table can
// hold the per-row forms without nesting them inside another form.
const bookKnownMarkBulkFormID = "book-known-mark-bulk"

// bookWordSummaryView is Book detail's Words in this book card: the counts of
// the Book's words in each Study state and the first ten Not yet introduced
// words, from one Vocabulary read.
type bookWordSummaryView struct {
	BookID            string
	Language          string
	Problem           bookWordsProblem
	Page              domain.VocabularyBrowsePage
	ComingUpAvailable bool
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

// vocabularyRowSelectLabel names the row's checkbox for the bulk action, with
// its part of speech so homographs stay apart.
func vocabularyRowSelectLabel(language string, row domain.VocabularyBrowseRow) string {
	label := "Select " + vocabularyBrowseRowLemma(language, row)
	if row.UPOS != "" {
		label += " (" + concordancePartOfSpeechName(row.UPOS) + ")"
	}
	return label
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
func (v bookWordSummaryView) lemmaCount() int64 {
	var total int64
	for _, count := range v.Page.StudyStateCounts {
		total += count
	}
	return total
}

// hasCurrentAnalysis reports whether the loaded page describes a Book with a
// current completed analysis.
func (v bookWordSummaryView) hasCurrentAnalysis() bool {
	return len(v.Page.Books) > 0 && v.Page.Books[0].HasCurrentAnalysis
}

// failed reports whether the one Vocabulary read failed or timed out.
func (v bookWordSummaryView) failed() bool {
	return v.Problem == bookWordsFailed || v.Problem == bookWordsTimedOut
}

// countsUnavailable reports whether the card must withhold counts because the
// Book's Vocabulary counts could not be rebuilt.
func (v bookWordSummaryView) countsUnavailable() bool {
	return v.Problem == bookWordsReady && v.hasCurrentAnalysis() && v.Page.BrowseCountsUnavailable
}

// countsUpdating reports whether the card must withhold counts while the
// language's Vocabulary counts rebuild.
func (v bookWordSummaryView) countsUpdating() bool {
	return v.Problem == bookWordsReady && v.hasCurrentAnalysis() && v.Page.BrowseCountsUpdating
}

// noWords reports whether the analyzed Book has no words to list at all.
func (v bookWordSummaryView) noWords() bool {
	return v.Problem == bookWordsReady && v.hasCurrentAnalysis() &&
		!v.Page.BrowseCountsUpdating && !v.Page.BrowseCountsUnavailable &&
		(v.Page.ScopedInventoryTotal == 0 || v.lemmaCount() == 0)
}

// countsShown reports whether the summary shows the Book's exact Study state
// counts and its preview or empty-preview message.
func (v bookWordSummaryView) countsShown() bool {
	return v.Problem == bookWordsReady && v.hasCurrentAnalysis() &&
		!v.Page.BrowseCountsUpdating && !v.Page.BrowseCountsUnavailable &&
		v.Page.ScopedInventoryTotal > 0 && v.lemmaCount() > 0
}

// notIntroducedCount is how many of the Book's words are Not yet introduced.
func (v bookWordSummaryView) notIntroducedCount() int64 {
	return v.Page.StudyStateCounts[domain.VocabularyStudyNotIntroduced]
}

// previewRows is the first ten rows of the one Vocabulary read: the Book's
// most frequent Not yet introduced words in order.
func (v bookWordSummaryView) previewRows() []domain.VocabularyBrowseRow {
	if len(v.Page.Rows) > 10 {
		return v.Page.Rows[:10]
	}
	return v.Page.Rows
}

// rowOrigin is the Vocabulary Concordance origin for one preview word: this
// Book, Not yet introduced, page 1, the row and the loaded evidence revision.
func (v bookWordSummaryView) rowOrigin(row domain.VocabularyBrowseRow) browseOrigin {
	return browseOrigin{
		Vocabulary: true, Language: v.Language, Books: []string{v.BookID},
		State: string(domain.VocabularyStudyNotIntroduced), Page: 1,
		Revision: v.Page.CorpusRevision,
		Row:      browseRowKey(row.UPOS, row.CanonicalLemma, row.LexicalDiscriminator),
	}
}

// browseAllURL is the Vocabulary list with this Book selected and no filters.
func (v bookWordSummaryView) browseAllURL() string {
	return vocabularyURL(v.Language, vocabularyAddress{Books: []string{v.BookID}})
}

// comingUpURL is the Vocabulary list with this Book selected and Coming up on.
func (v bookWordSummaryView) comingUpURL() string {
	return vocabularyURL(v.Language, vocabularyAddress{Books: []string{v.BookID}, Upcoming: true})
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
func bookWordStateCountURL(view bookWordSummaryView, state string) string {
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

// bookActionPath is where a Book action returns: the Vocabulary or held page
// named in back, the Book's detail page or Activity when the form came from
// it, otherwise Reading.
func bookActionPath(r *http.Request, bookID string) string {
	rawBack := r.FormValue("back")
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

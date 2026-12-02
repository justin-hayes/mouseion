package webapp

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

const (
	myBooksPageSize = 25
	// notPreparedYetNote is shown while a classical Book has no current
	// analysis, and is the refusal To Read gives for it.
	notPreparedYetNote = "Not prepared yet."
	// myBooksNeedsActionValue is the value of the needs query parameter that
	// shows only the Books with a status line.
	myBooksNeedsActionValue = "action"
	// myBooksSortReadableValue is the value of the sort query parameter that
	// orders the tab by Mature coverage, most readable first (ADR 0136 §3).
	// Every other address, including no sort parameter at all, keeps the
	// neutral title order.
	myBooksSortReadableValue = "readable"
)

// myBookEditionLabel is the edition a classical Book shows under its author.
// It is empty for every other Book.
func myBookEditionLabel(book domain.MyBook) string {
	if book.ReadingUnit == nil {
		return ""
	}
	return strings.TrimSpace(book.ReadingUnit.EditionLabel)
}

// myBookMarginEvidence summarizes facts for the current source analysis only.
// Empty evidence stays empty; it is never converted into a failure or 0%.
func myBookMarginEvidence(book domain.MyBook) string {
	if acquisition, ok := pendingLibraryFileAcquisitionFor(book); ok {
		// A Read Book's new pushed file presents its failure ahead of the
		// finished date, so its Retry has a reason beside it.
		return acquisition.note()
	}
	if book.WorkflowBucket() == domain.MyBookBucketRead && book.LatestCompletionAt != nil {
		return "Finished " + myBooksCompletionDateLabel(book.LatestCompletionAt) + "."
	}
	if preparation, ok := classicalPreparationFor(book); ok {
		return preparation.Label + "."
	}
	if acquisition, ok := epubAcquisitionFor(book); ok {
		return acquisition.note()
	}
	if book.AwaitingPreparation() {
		return notPreparedYetNote
	}
	if book.Acquired == nil {
		return ""
	}
	notes := myBookAnalysisMarginNotes(book)
	return strings.Join(notes, " ")
}

// myBookAnalysisMarginNotes describes the current analysis. It names the
// re-analysis in flight first, then the published evidence it shadows.
func myBookAnalysisMarginNotes(book domain.MyBook) []string {
	classification := book.Classification()
	var notes []string
	if note := reanalysisMarginNote(classification); note != "" {
		notes = append(notes, note)
	}
	switch {
	case classification.PublicationPending():
		notes = append(notes, analysisPublicationPendingNote)
	case classification.Phase == domain.PhaseAnalyzing:
		notes = append(notes, "Analysis running.")
	case classification.Phase == domain.PhaseFailed:
		notes = append(notes, analysisFailureSentence(classification.FailureCode))
	case classification.Phase == domain.PhaseCancelled:
		notes = append(notes, "Analysis cancelled.")
	case classification.Phase == domain.PhaseStale:
		notes = append(notes, "Analysis out of date.")
	case classification.Phase == domain.PhaseAnalyzed:
		if note := myBookCoverageMarginNote(book); note != "" {
			notes = append(notes, note)
		}
	case classification.Phase == domain.PhaseNotAnalyzed:
		if classification.Evidence == domain.BookUnavailable {
			notes = append(notes, "Content unavailable.")
		} else {
			notes = append(notes, "Not analysed yet.")
		}
	}
	return notes
}

// myBookCoverageMarginNote reports the running-word coverage the current
// analysis published: the share Mature, then the lighter share that also counts
// words in study (ADR 0136 §3). A Book whose counts are not ready reports
// Updating rather than 0%.
func myBookCoverageMarginNote(book domain.MyBook) string {
	if book.CoverageTotalTokens <= 0 {
		return "Coverage updating."
	}
	mature := max(min(book.CoverageMatureTokens, book.CoverageTotalTokens), 0)
	inStudy := max(min(book.CoverageInStudyTokens, book.CoverageTotalTokens), mature)
	percent := float64(mature) * 100 / float64(book.CoverageTotalTokens)
	note := fmt.Sprintf("%.1f%% of running words Mature.", percent)
	if bandTarget, gap := domain.CoverageGapToNextBand(mature, book.CoverageTotalTokens); bandTarget > 0 {
		note += fmt.Sprintf(" %d more words to reach %d%%.", gap, bandTarget)
	}
	note += fmt.Sprintf(" %.1f%% with words in study.", float64(inStudy)*100/float64(book.CoverageTotalTokens))
	return note
}

// reanalysisMarginNote names a newer run that a published analysis outlives.
// The published analysis stays the evidence, so the note is secondary.
func reanalysisMarginNote(classification domain.BookEvidenceClassification) string {
	if !classification.ReAnalysisShadowed() {
		return ""
	}
	switch classification.Run {
	case domain.RunQueued:
		return "Re-analysis queued."
	case domain.RunRunning:
		return "Re-analysis running."
	case domain.RunFailed:
		if reason := analysisFailureReason(classification.FailureCode); reason != "" {
			return "Re-analysis failed. " + reason
		}
		return "Re-analysis failed."
	case domain.RunCancelled:
		return "Re-analysis cancelled."
	case domain.RunNone, domain.RunPublicationPending, domain.RunPublicationFailed, domain.RunCompleted:
	}
	return ""
}

func myBookEvidenceRecovery(book domain.MyBook) string {
	if pendingLibraryFileRetry(book) {
		// The kept file is retried in place: the Book keeps its disposition
		// and stays the Current reading.
		return epubAcquisitionRetryLabel
	}
	action := myBookActionableRecovery(book)
	if action == "" {
		return ""
	}
	if book.WorkflowBucket() == domain.MyBookBucketToRead || book.WorkflowBucket() == domain.MyBookBucketStarted {
		return action
	}
	if book.CompletionCount > 0 {
		return action + " by reading again"
	}
	return action + " by moving to To Read"
}

// myBookActionableRecovery names the recovery the Book's applicable evidence
// offers. The caller adds the disposition-specific suffix.
func myBookActionableRecovery(book domain.MyBook) string {
	if preparation, ok := classicalPreparationFor(book); ok {
		if !preparation.Actionable {
			return ""
		}
		return preparation.Recovery
	}
	if acquisition, ok := epubAcquisitionFor(book); ok {
		if !acquisition.Actionable {
			return ""
		}
		return acquisition.Recovery
	}
	if book.Acquired == nil {
		return ""
	}
	return classicalRecoveryLabel(book.Classification().Recovery)
}

func myBookEvidenceRecoveryURL(book domain.MyBook) string {
	if book.WorkflowBucket() == domain.MyBookBucketToRead || pendingLibraryFileRetry(book) {
		return readingReanalyzeURL(book.Book.ID)
	}
	if book.CompletionCount > 0 {
		return "/library/books/" + url.PathEscape(book.Book.ID) + "/read-again"
	}
	return "/library/books/" + url.PathEscape(book.Book.ID) + "/to-read"
}

// MyBooksBrowseState carries the server-rendered collection controls and
// result state. Enabled deliberately distinguishes the new read model from
// the zero-value legacy rendering used by lightweight stores.
type MyBooksBrowseState struct {
	Enabled       bool
	Query         string
	NeedsAction   bool
	MostReadable  bool
	Language      string
	LanguageLabel string
	AllCount      int
	ScopeTotal    int
	Total         int
	TextNoMatch   bool
	StartedCount  int
	OnHoldCount   int
	ToReadCount   int
	ReadCount     int
	// CurrentReading is the language's Current reading, pinned above the
	// Books. It is set only on a full-page render.
	CurrentReading *readingBookView
}

// myBooksFilteredURL is the one place the Reading page's search and filter
// controls are spelled. The page shows every bucket as its own section, so a
// section is addressed by its anchor, never by a filter parameter.
func myBooksFilteredURL(language, query string, needsAction, mostReadable bool) string {
	values := url.Values{}
	if needsAction {
		values.Set("needs", myBooksNeedsActionValue)
	}
	if mostReadable {
		values.Set("sort", myBooksSortReadableValue)
	}
	if query != "" {
		values.Set("q", query)
	}
	encoded := values.Encode()
	if encoded == "" {
		return readingPath(language)
	}
	return readingPath(language) + "?" + encoded
}

// readingPath is the Reading address for a language, unprefixed only when the
// learner has no study language.
func readingPath(language string) string {
	return studyLanguagePath(pageKindReading, language)
}

// myBookStudyLanguage is the language a Book belongs to, empty until chosen.
func myBookStudyLanguage(book domain.MyBook) string {
	if book.Book.LanguageState != domain.LanguageChosen {
		return ""
	}
	return canonicalization.NormalizeLanguage(book.Book.LanguageTag)
}

// readingPathLanguage reads the language of a Reading path: "/reading" has
// none, and "/de/reading" is German. The retired "/library" spellings of an
// older page are read the same way. Any other path is not Reading.
func readingPathLanguage(path string) (language string, ok bool) {
	if path == "/reading" || path == "/library" {
		return "", true
	}
	prefix, rest, found := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if !found || (rest != "reading" && rest != "library") || !isLanguageSegment(prefix) {
		return "", false
	}
	return canonicalization.NormalizeLanguage(prefix), true
}

// parseMyBooksBrowseRequest reads the Reading request. The retired disposition
// and read-history parameters are accepted and ignored, so an old bookmark
// still opens the page instead of a not-found response.
func parseMyBooksBrowseRequest(rURL *url.URL) (myBooksLibraryRequest, bool) {
	values := rURL.Query()
	request := myBooksLibraryRequest{query: strings.TrimSpace(values.Get("q"))}
	switch values.Get("needs") {
	case "":
	case myBooksNeedsActionValue:
		request.needsAction = true
	default:
		return myBooksLibraryRequest{}, false
	}
	switch values.Get("sort") {
	case "":
	case myBooksSortReadableValue:
		request.mostReadable = true
	default:
		return myBooksLibraryRequest{}, false
	}
	return request, true
}

// myBooksReturnURL validates a posted return location. Only a local Reading
// address is honored, so an action can return to the exact browse state without
// becoming an open redirect. The result is in language, the Book's own; a
// return location in another language keeps none of its browse state.
func myBooksReturnURL(raw, language string) string {
	raw = strings.TrimSpace(raw)
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" {
		return readingPath(language)
	}
	returnLanguage, ok := readingPathLanguage(parsed.Path)
	if !ok {
		return readingPath(language)
	}
	if language == "" {
		language = returnLanguage
	}
	if returnLanguage != "" && returnLanguage != language {
		return readingPath(language)
	}
	values := parsed.Query()
	values.Del("message")
	values.Del("error")
	request, ok := parseMyBooksBrowseRequest(&url.URL{RawQuery: values.Encode()})
	if !ok {
		return readingPath(language)
	}
	return myBooksFilteredURL(language, request.query, request.needsAction, request.mostReadable)
}

// myBookSearchURL searches the page for the Book's title.
func myBookSearchURL(book domain.MyBook) string {
	return myBooksFilteredURL(myBookStudyLanguage(book), book.Book.Title, false, false)
}

// myBooksResultsURL is the page's current search and filter state.
func myBooksResultsURL(browse MyBooksBrowseState) string {
	return myBooksFilteredURL(browse.Language, browse.Query, browse.NeedsAction, browse.MostReadable)
}

// myBooksClearSearchURL keeps every control except the search text.
func myBooksClearSearchURL(browse MyBooksBrowseState) string {
	return myBooksFilteredURL(browse.Language, "", browse.NeedsAction, browse.MostReadable)
}

// myBooksNeedsActionToggleURL turns the needs-action filter on or off and keeps
// every other control.
func myBooksNeedsActionToggleURL(browse MyBooksBrowseState) string {
	return myBooksFilteredURL(browse.Language, browse.Query, !browse.NeedsAction, browse.MostReadable)
}

// myBooksSortToggleURL switches between the neutral title order and the
// most-readable order and keeps every other control.
func myBooksSortToggleURL(browse MyBooksBrowseState) string {
	return myBooksFilteredURL(browse.Language, browse.Query, browse.NeedsAction, !browse.MostReadable)
}

// myBookBucketURL names the section where a Book is listed.
func myBookBucketURL(book domain.MyBook) string {
	language := myBookStudyLanguage(book)
	switch book.WorkflowBucket() {
	case domain.MyBookBucketStarted:
		return readingPath(language) + "#reading-started"
	case domain.MyBookBucketOnHold:
		return readingPath(language) + "#reading-on-hold"
	case domain.MyBookBucketToRead:
		return readingPath(language) + "#reading-to-read"
	case domain.MyBookBucketRead:
		return readingPath(language) + "#reading-read"
	default:
		return readingPath(language)
	}
}

func myBooksReadCountLabel(count int) string {
	if count == 1 {
		return "1 completion"
	}
	return fmt.Sprintf("%d completions", count)
}

func myBooksCompletionSourceLabel(book domain.MyBook) string {
	switch book.LatestCompletionSource {
	case domain.ReadingCompletionPreviouslyRead:
		return "Read before Mouseion"
	case domain.ReadingCompletionDevice:
		if book.LatestCompletionDeviceName != "" {
			return "Finished on " + book.LatestCompletionDeviceName
		}
		return "Finished on a Device"
	default:
		return "Finished in Mouseion"
	}
}

func myBooksCompletionDateLabel(completedAt *time.Time) string {
	if completedAt == nil {
		return "Date unavailable"
	}
	return completedAt.Local().Format("2 Jan 2006")
}

func myBookBucketLabel(bucket domain.MyBookBucket) string {
	switch bucket {
	case domain.MyBookBucketStarted:
		return "Started"
	case domain.MyBookBucketOnHold:
		return "On hold"
	case domain.MyBookBucketToRead:
		return "To Read"
	case domain.MyBookBucketRead:
		return "Read"
	default:
		return ""
	}
}

func myBookWorkflowLabel(book domain.MyBook) string {
	return myBookBucketLabel(book.WorkflowBucket())
}

func myBookWorkflowTone(book domain.MyBook) StatusTone {
	if book.WorkflowBucket() == domain.MyBookBucketStarted {
		return StatusInfo
	}
	return StatusNeutral
}

// myBookDisplayTitle names a classical constituent Book by its Work and place,
// such as "Histories, Book 1". A whole-work unit keeps the Work title.
func myBookDisplayTitle(book domain.MyBook) string {
	title := book.Book.Title
	if unit := book.ReadingUnit; unit != nil {
		if strings.TrimSpace(unit.WorkTitle) != "" {
			title = unit.WorkTitle
		}
		if number, _, ok := unit.BookPosition(); ok {
			return fmt.Sprintf("%s, Book %d", title, number)
		}
	}
	return title
}

// myBookPositionLabel is a constituent Book's reviewed place in its Work. A
// whole-work unit has no position.
func myBookPositionLabel(book domain.MyBook) string {
	if unit := book.ReadingUnit; unit != nil {
		if number, total, ok := unit.BookPosition(); ok {
			return fmt.Sprintf("Book %d of %d", number, total)
		}
	}
	return ""
}

func myBookTitlePlate(book domain.MyBook) titlePlate {
	return newTitlePlate(myBookDisplayTitle(book), myBookOriginalTitle(book), book.Book.LanguageTag, book.Book.Author)
}

func myBookOriginalTitle(book domain.MyBook) string {
	return readingUnitOriginalTitle(book.ReadingUnit)
}

// myBooksSection is one bucket group on the Reading page.
type myBooksSection struct {
	Bucket domain.MyBookBucket
	ID     string
	Label  string
	Books  []domain.MyBook
}

// myBooksSections groups the visible Books into the Reading page's order:
// Started, On hold, To Read, Read. To Read keeps the optional most-readable
// sort; every other section keeps the store's title order.
func myBooksSections(books []domain.MyBook, mostReadable bool) []myBooksSection {
	sections := []myBooksSection{
		{Bucket: domain.MyBookBucketStarted, ID: "reading-started", Label: "Started"},
		{Bucket: domain.MyBookBucketOnHold, ID: "reading-on-hold", Label: "On hold"},
		{Bucket: domain.MyBookBucketToRead, ID: "reading-to-read", Label: "To Read"},
		{Bucket: domain.MyBookBucketRead, ID: "reading-read", Label: "Read"},
	}
	for i := range sections {
		for _, book := range books {
			if book.WorkflowBucket() == sections[i].Bucket {
				sections[i].Books = append(sections[i].Books, book)
			}
		}
	}
	if mostReadable {
		domain.SortMyBooksMostReadableFirst(sections[2].Books)
	}
	return sections
}

func myBooksSelectedAttributes(selected bool) templ.Attributes {
	if selected {
		return templ.Attributes{"aria-current": "page"}
	}
	return nil
}

func myBooksResultCount(total int) string {
	if total == 1 {
		return "1 book found"
	}
	return fmt.Sprintf("%d books found", total)
}

func myBooksHasActiveResultFilter(browse MyBooksBrowseState) bool {
	return browse.Query != "" || browse.NeedsAction
}

func myBooksResultAnnouncementAttributes() templ.Attributes {
	return templ.Attributes{"role": "status", "aria-live": "polite", "aria-atomic": "true"}
}

func myBooksLanguageName(browse MyBooksBrowseState) string {
	if browse.LanguageLabel != "" {
		return browse.LanguageLabel
	}
	return browse.Language
}

func myBooksBookInLanguage(browse MyBooksBrowseState, book domain.MyBook) bool {
	if browse.Language == "" {
		return true
	}
	return book.Book.LanguageState == domain.LanguageChosen && strings.EqualFold(strings.TrimSpace(book.Book.LanguageTag), browse.Language)
}

// myBooksBrowseBooks is the page's Books in the active language. Store-backed
// browsing already supplies exactly the page; lightweight callers such as the
// in-memory fixture store pass an unfiltered slice.
func myBooksBrowseBooks(browse MyBooksBrowseState, books []domain.MyBook) []domain.MyBook {
	visible := make([]domain.MyBook, 0, len(books))
	for _, book := range books {
		if myBooksBookInLanguage(browse, book) {
			visible = append(visible, book)
		}
	}
	return visible
}

// myBookNeedsAction is the status line of a Book that needs the learner's
// action, derived only from evidence the Book already carries. A Book with
// nothing to do has no status line and is never listed by the needs-action
// filter. The first applicable state wins, most basic first.
func myBookNeedsAction(book domain.MyBook) (string, bool) {
	if book.Book.LanguageState != domain.LanguageChosen {
		return "Choose a Book language.", true
	}
	if status, ok := myBookEvidenceNeedsAction(book); ok {
		return status, true
	}
	if _, candidate := myBookAnalysisUpdate(book); candidate != nil {
		return "Analysis update available.", true
	}
	if myBookSourceStructureUpdate(book) != nil {
		return "Main-text selection update available.", true
	}
	return "", false
}

// myBookEvidenceNeedsAction reports a failed acquisition or preparation, and a
// failed or stale analysis.
func myBookEvidenceNeedsAction(book domain.MyBook) (string, bool) {
	classification := book.Classification()
	switch classification.Acquisition.State {
	case domain.AcquisitionNone, domain.AcquisitionInProgress:
	default:
		return "Acquisition failed.", true
	}
	switch classification.Preparation.State {
	case domain.PreparationFetchFailed, domain.PreparationImportFailed, domain.PreparationSourceRefused,
		domain.PreparationWithdrawn, domain.PreparationCatalogUnavailable:
		return "Preparation failed.", true
	case domain.PreparationNone, domain.PreparationQueued, domain.PreparationRunning, domain.PreparationCleared:
	}
	if book.Acquired == nil {
		return "", false
	}
	if attention, ok := analysisAttentionFor(classification); ok {
		switch attention {
		case analysisAttentionFailed:
			return "Analysis failed.", true
		case analysisAttentionReAnalysisFailed:
			return "Re-analysis failed.", true
		case analysisAttentionStale:
			return "Analysis out of date.", true
		}
	}
	return "", false
}

// myBookCanReadNext reports whether a row offers Read next: a To Read Book with
// current analysis and a chosen Book language that is not already the Current
// reading. The server still refuses a stale request (ADR 0136 §4).
func myBookCanReadNext(book domain.MyBook) bool {
	return book.WorkflowBucket() == domain.MyBookBucketToRead && !book.IsCurrentReading &&
		book.Book.LanguageState == domain.LanguageChosen &&
		book.Acquired != nil && analysisReadyForReading(*book.Acquired)
}

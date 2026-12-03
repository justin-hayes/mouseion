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
// A queued or running job says how long it has been waiting or running at now.
// Ready coverage is spelled out as a sentence after the other notes.
func myBookMarginEvidence(book domain.MyBook, now time.Time) string {
	margin := myBookMarginFor(book, now)
	if !margin.Coverage.Ready {
		return margin.Evidence
	}
	return strings.TrimSpace(margin.Evidence + " " + myBookCoverageMarginNote(book))
}

// myBookMargin is a Reading row's margin: the evidence notes, and the coverage
// of an analysed Book once its counts are ready, which the row shows as figures
// instead of a sentence.
type myBookMargin struct {
	Evidence string
	Coverage comprehensionView
}

// myBookMarginFor is the Book's margin at now. Only an analysed Book whose
// counts are ready has coverage; every other Book keeps a note instead.
func myBookMarginFor(book domain.MyBook, now time.Time) myBookMargin {
	if acquisition, ok := pendingLibraryFileAcquisitionFor(book); ok {
		// A Read Book's new pushed file presents its failure ahead of the
		// finished date, so its Retry has a reason beside it.
		return myBookMargin{Evidence: acquisition.note(now)}
	}
	if book.WorkflowBucket() == domain.MyBookBucketRead && book.LatestCompletionAt != nil {
		return myBookMargin{Evidence: "Finished " + myBooksCompletionDateLabel(book.LatestCompletionAt) + "."}
	}
	if preparation, ok := classicalPreparationFor(book); ok {
		return myBookMargin{Evidence: preparation.note(now)}
	}
	if acquisition, ok := epubAcquisitionFor(book); ok {
		return myBookMargin{Evidence: acquisition.note(now)}
	}
	if book.AwaitingPreparation() {
		return myBookMargin{Evidence: notPreparedYetNote}
	}
	if book.Acquired == nil {
		return myBookMargin{}
	}
	notes, coverage := myBookAnalysisMarginNotes(book, now)
	return myBookMargin{Evidence: strings.Join(notes, " "), Coverage: coverage}
}

// myBookAnalysisMarginNotes describes the current analysis. It names the
// re-analysis in flight first, then the published evidence it shadows. An
// analysed Book whose counts are ready returns its coverage instead of a note.
func myBookAnalysisMarginNotes(book domain.MyBook, now time.Time) ([]string, comprehensionView) {
	classification := book.Classification()
	var notes []string
	var coverage comprehensionView
	if note := reanalysisMarginNote(classification, now); note != "" {
		notes = append(notes, note)
	}
	switch {
	case classification.PublicationFailed():
		notes = append(notes, analysisPublicationFailedLabel+". "+analysisPublicationFailedReason)
	case classification.PublicationPending():
		notes = append(notes, analysisPublicationPendingNote)
	case classification.Phase == domain.PhaseAnalyzing:
		notes = append(notes, bookJobActivityNote("Analysis", classification.Job, now))
	case classification.Phase == domain.PhaseFailed:
		notes = append(notes, analysisFailureSentence(classification.FailureCode))
	case classification.Phase == domain.PhaseCancelled:
		notes = append(notes, "Analysis cancelled. "+analysisStoppedReason)
	case classification.Phase == domain.PhaseStale:
		notes = append(notes, "Analysis out of date.")
	case classification.Phase == domain.PhaseAnalyzed:
		coverage = myBookComprehension(book)
		if !coverage.Ready {
			// Counts that are not ready read Updating rather than 0%.
			notes = append(notes, "Coverage updating.")
		}
	case classification.Phase == domain.PhaseNotAnalyzed:
		if classification.Evidence == domain.BookUnavailable {
			notes = append(notes, "Content unavailable.")
		} else {
			notes = append(notes, "Not analysed yet.")
		}
	}
	return notes, coverage
}

// myBookComprehension is the running-word coverage the current analysis
// published (ADR 0136 §3), or no coverage while its counts are not ready.
func myBookComprehension(book domain.MyBook) comprehensionView {
	return newComprehensionView(book.CoverageMatureTokens, book.CoverageInStudyTokens, book.CoverageTotalTokens)
}

// myBookCoverageMarginNote spells ready coverage as a sentence: the share
// Mature, the words missing to the next band, then the lighter share that also
// counts words in study. The caller has checked that the counts are ready.
func myBookCoverageMarginNote(book domain.MyBook) string {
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
func reanalysisMarginNote(classification domain.BookEvidenceClassification, now time.Time) string {
	if !classification.ReAnalysisShadowed() {
		return ""
	}
	switch classification.Run {
	case domain.RunQueued, domain.RunRunning:
		return bookJobActivityNote("Re-analysis", classification.Job, now)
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
		// The kept file is retried in place: the Book keeps its Reading state
		// and stays the Current reading.
		return epubAcquisitionRetryLabel
	}
	return myBookActionableRecovery(book)
}

// myBookActionableRecovery names the recovery the Book's applicable evidence
// offers. The caller adds the bucket-specific suffix.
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
	// Every Book in Reading is prepared through the one retry route; no bucket
	// or completion changes which form the recovery uses.
	return readingReanalyzeURL(book.Book.ID)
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
	// CurrentReading is the language's Current reading, pinned above the
	// Books. It is set only on a full-page render.
	CurrentReading *readingBookView
	// Now is the time a queued or running job's elapsed time counts to.
	Now time.Time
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

func myBookWorkflowLabel(book domain.MyBook) string {
	return book.ReadingBucket.Label()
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
		{Bucket: domain.MyBookBucketStarted, ID: "reading-started", Label: domain.ReadingBucketStarted.Label()},
		{Bucket: domain.MyBookBucketOnHold, ID: "reading-on-hold", Label: domain.ReadingBucketOnHold.Label()},
		{Bucket: domain.MyBookBucketToRead, ID: "reading-to-read", Label: domain.ReadingBucketToRead.Label()},
		{Bucket: domain.MyBookBucketRead, ID: "reading-read", Label: domain.ReadingBucketRead.Label()},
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
// action at now, derived only from evidence the Book already carries. A Book
// with nothing to do has no status line and is never listed by the
// needs-action filter. The first applicable state wins, most basic first.
func myBookNeedsAction(book domain.MyBook, now time.Time) (string, bool) {
	if book.Book.LanguageState != domain.LanguageChosen {
		return "Choose a Book language.", true
	}
	if status, ok := myBookEvidenceNeedsAction(book, now); ok {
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

// myBookEvidenceNeedsAction reports a failed acquisition or preparation, a
// Book job that may be stuck at now, and a failed, unpublished, cancelled or
// stale analysis.
func myBookEvidenceNeedsAction(book domain.MyBook, now time.Time) (string, bool) {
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
	if label, _, ok := bookJobMaybeStuckStatus(classification.Job, now); ok {
		return label + ".", true
	}
	if book.Acquired == nil {
		return "", false
	}
	if attention, ok := analysisAttentionFor(classification); ok {
		switch attention {
		case analysisAttentionFailed:
			return "Analysis failed.", true
		case analysisAttentionPublicationFailed:
			return analysisPublicationFailedLabel + ".", true
		case analysisAttentionCancelled:
			return analysisStoppedLabel + ".", true
		case analysisAttentionReAnalysisFailed:
			return "Re-analysis failed.", true
		case analysisAttentionStale:
			return "Analysis out of date.", true
		}
	}
	return "", false
}

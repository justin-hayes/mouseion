package webapp

import (
	"fmt"
	"net/url"
	"sort"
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
	// myBooksLegacyNeedsActionValue is the value of the retired needs query
	// parameter that showed only the Books needing action. An address that
	// still carries it is redirected to the Needs action filter.
	myBooksLegacyNeedsActionValue = "action"
	// myBooksSortReadableValue is the value of the sort query parameter that
	// orders the tab by Mature coverage, most readable first (ADR 0136 §3).
	// Every other address, including no sort parameter at all, keeps the
	// neutral title order.
	myBooksSortReadableValue = "readable"
	// myBooksLanguageFilterParam is the query parameter that narrows the "Your
	// books" sections to one language (ADR 0155 §1). It is not a study
	// language: Reading itself stays cross-language.
	myBooksLanguageFilterParam = "language"
)

// myBookEditionLabel is the edition a classical Book shows under its author.
// It is empty for every other Book.
func myBookEditionLabel(book domain.MyBook) string {
	if book.ReadingUnit == nil {
		return ""
	}
	return strings.TrimSpace(book.ReadingUnit.EditionLabel)
}

// myBookMarginEvidence summarizes facts for the current source analysis only,
// as Book detail's Analysis card says them. Empty evidence stays empty; it is
// never converted into a failure or 0%. A queued or running job says how long
// it has been waiting or running at now. Ready coverage is not a sentence: it
// shows as figures.
func myBookMarginEvidence(book domain.MyBook, now time.Time) string {
	return myBookMarginFor(book, now).Evidence
}

// myBookMargin is a Reading row's margin: the evidence notes, and the coverage
// of an analysed Book once its counts are ready, which the row shows as figures
// instead of a sentence.
type myBookMargin struct {
	Evidence string
	Coverage comprehensionView
}

// myBookMarginFor is the Book's margin at now. A Read Book shows when it was
// finished instead of its evidence, unless its new pushed file failed or is
// being prepared. Only an analysed Book whose counts are ready has coverage;
// every other Book keeps a note instead.
func myBookMarginFor(book domain.MyBook, now time.Time) myBookMargin {
	if _, pending := pendingLibraryFileAcquisitionFor(book); !pending &&
		book.WorkflowBucket() == domain.MyBookBucketRead && book.LatestCompletionAt != nil {
		return myBookMargin{Evidence: "Finished " + myBooksCompletionDateLabel(book.LatestCompletionAt) + "."}
	}
	return myBookEvidenceMargin(book, now)
}

// myBookEvidenceMargin is the Book's evidence at now whatever its Reading
// status: the note a Preparing row and the attention block show. The first
// applicable source wins: a pushed file's preparation, classical preparation,
// EPUB acquisition, then the analysis.
func myBookEvidenceMargin(book domain.MyBook, now time.Time) myBookMargin {
	if acquisition, ok := pendingLibraryFileAcquisitionFor(book); ok {
		// A Read Book's new pushed file presents its failure ahead of the
		// finished date, so its Retry has a reason beside it.
		return myBookMargin{Evidence: acquisition.note(now)}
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
	case domain.RunPublicationPending:
		return "Re-analysis in progress."
	case domain.RunNone, domain.RunPublicationFailed, domain.RunCompleted:
		// A failed publication is the Book's own note.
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
	Enabled bool
	Query   string
	// Filter is the segmented status filter's choice: All, Needs action or
	// Preparing.
	Filter        myBooksFilter
	MostReadable  bool
	LanguageLabel string
	// LanguageFilter is the active choice of the "Your books" language
	// filter: empty for All. It narrows only the sections; the hero, Needs
	// your attention and the Updates notice stay cross-language.
	LanguageFilter string
	// LanguageFilterLabel names LanguageFilter in English, empty for All.
	LanguageFilterLabel string
	// LanguageOptions are All and one option per language with Books, with
	// counts over every Book of that language on Reading.
	LanguageOptions []myBooksLanguageOption
	AllCount        int
	ScopeTotal      int
	Total           int
	TextNoMatch     bool
	// CurrentReading is the language's Current reading, pinned above the
	// Books. It is set only on a full-page render.
	CurrentReading *readingBookView
	// StudyToday is the Study today panel beside the hero, nil when it is
	// hidden. It is set only on a full-page render.
	StudyToday *readingStudyTodayView
	// ReadingTime is the Reading time panel under it, nil when it is hidden. It
	// is set only on a full-page render.
	ReadingTime *readingTimePanelView
	// AlsoReading are the Started Books featured beside the hero, most recently
	// read first. It is set only on a full-page render.
	AlsoReading []readingBookView
	// RecentLookups are the Current reading's latest Lookups. It is set only
	// on a full-page render.
	RecentLookups bookLookupsView
	// ShowLanguageLabels reports that the Started Books span two or more
	// languages, so the rows name each Book's language (ADR 0155 §5).
	ShowLanguageLabels bool
	// Remaining are the other Started Books the summary row counts and names,
	// most recently read first. It is set only on a full-page render.
	Remaining []domain.MyBook
	// Onboarding is the new-user checklist. It is set only on a full-page
	// render, while the learner has not finished its steps or started a Book,
	// and takes the place of the masthead and the empty state; the Book list
	// follows it.
	Onboarding *onboardingView
	// Now is the time a queued or running job's elapsed time counts to.
	Now time.Time
	// Jobs are the Books' preparation job rows by Book id, read for the step
	// progress a preparing row shows.
	Jobs map[string][]domain.BookPreparationJob
	// States are the language's Books grouped by state at Now, whatever the
	// search: the attention block, the updates notice and the filter counts
	// read them. They are set only on a full-page render.
	States myBooksStates
	// OutOfBandFilter makes an enhanced partial also replace the segmented
	// filter, whose links carry the search.
	OutOfBandFilter bool
}

// myBooksOutOfBandAttributes mark an element htmx swaps by its id beside the
// response's target.
func myBooksOutOfBandAttributes(outOfBand bool) templ.Attributes {
	if !outOfBand {
		return nil
	}
	return templ.Attributes{"hx-swap-oob": "true"}
}

// myBooksBrowseSettings are the address-carried controls of "Your books": the
// search, status filter, sort and language filter.
type myBooksBrowseSettings struct {
	Query          string
	Filter         myBooksFilter
	MostReadable   bool
	LanguageFilter string
}

// settings is the browse state's address-carried controls.
func (browse MyBooksBrowseState) settings() myBooksBrowseSettings {
	return myBooksBrowseSettings{
		Query:          browse.Query,
		Filter:         browse.Filter,
		MostReadable:   browse.MostReadable,
		LanguageFilter: browse.LanguageFilter,
	}
}

// settings is the request's address-carried controls.
func (request myBooksLibraryRequest) settings() myBooksBrowseSettings {
	return myBooksBrowseSettings{
		Query:          request.query,
		Filter:         request.filter,
		MostReadable:   request.mostReadable,
		LanguageFilter: request.languageFilter,
	}
}

// myBooksFilteredURL is the one place the Reading page's search and filter
// controls are spelled. The page shows every bucket as its own section, so a
// section is addressed by its anchor, never by a filter parameter. The
// language filter travels with every control that calls this builder.
func myBooksFilteredURL(settings myBooksBrowseSettings) string {
	values := url.Values{}
	if settings.Filter != myBooksFilterAll {
		values.Set(myBooksFilterParam, string(settings.Filter))
	}
	if settings.LanguageFilter != "" {
		values.Set(myBooksLanguageFilterParam, settings.LanguageFilter)
	}
	if settings.MostReadable {
		values.Set("sort", myBooksSortReadableValue)
	}
	if settings.Query != "" {
		values.Set("q", settings.Query)
	}
	encoded := values.Encode()
	if encoded == "" {
		return readingPath()
	}
	return readingPath() + "?" + encoded
}

// myBooksLanguageOption is one link of the "Your books" language filter: a
// language, or All when Language is empty, and how many Books it holds.
type myBooksLanguageOption struct {
	Language string
	Label    string
	Count    int
}

// myBooksLanguageOptions lists All and every language with Books in the
// collection, named in English, with counts over every Book of that language
// on Reading.
func myBooksLanguageOptions(books []domain.MyBook) []myBooksLanguageOption {
	counts := map[string]int{}
	for _, book := range books {
		if language := myBookStudyLanguage(book); language != "" {
			counts[language]++
		}
	}
	options := make([]myBooksLanguageOption, 0, len(counts)+1)
	options = append(options, myBooksLanguageOption{Label: fmt.Sprintf("All · %d", len(books)), Count: len(books)})
	languages := make([]string, 0, len(counts))
	for language := range counts {
		languages = append(languages, language)
	}
	sort.Slice(languages, func(i, j int) bool {
		left, right := englishLanguageName(languages[i]), englishLanguageName(languages[j])
		if left != right {
			return left < right
		}
		return languages[i] < languages[j]
	})
	for _, language := range languages {
		options = append(options, myBooksLanguageOption{
			Language: language,
			Label:    fmt.Sprintf("%s · %d", englishLanguageName(language), counts[language]),
			Count:    counts[language],
		})
	}
	return options
}

// myBooksActiveLanguageFilter resolves the address's language choice against
// the offered options. An unknown or absent language shows All.
func myBooksActiveLanguageFilter(filter string, options []myBooksLanguageOption) string {
	for _, option := range options {
		if option.Language != "" && option.Language == filter {
			return filter
		}
	}
	return ""
}

// myBooksLanguageFilterName names a language option for tests and styling; All
// has no parameter value of its own.
func myBooksLanguageFilterName(language string) string {
	if language == "" {
		return "all"
	}
	return language
}

// myBooksLanguageFilterChips reports whether the language filter switches from
// one segmented strip to wrapping chips: six or more languages, plus All.
func myBooksLanguageFilterChips(browse MyBooksBrowseState) bool {
	return len(browse.LanguageOptions) > 6
}

// myBooksLanguageFilterClass is the language filter's wrapper class: one
// segmented strip until six languages need wrapping chips.
func myBooksLanguageFilterClass(chips bool) string {
	if chips {
		return "language-chips"
	}
	return "segmented"
}

// myBooksLanguageFilterOptionClass is one language option's class in its
// segmented or chip presentation.
func myBooksLanguageFilterOptionClass(chips bool) string {
	if chips {
		return "language-chip"
	}
	return "segmented__option"
}

// readingPath is the one Reading address. Its language filter and browse state
// travel in the query, never in a language prefix.
func readingPath() string {
	return "/reading"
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
// still opens the page instead of a not-found response. The retired
// needs=action filter reads as the Needs action filter and is marked legacy,
// so the page can redirect it to the current address. The language filter is
// not validated here: an unknown or absent language shows All, so it is never
// a not-found.
func parseMyBooksBrowseRequest(rURL *url.URL) (myBooksLibraryRequest, bool) {
	values := rURL.Query()
	request := myBooksLibraryRequest{
		query:          strings.TrimSpace(values.Get("q")),
		languageFilter: canonicalization.NormalizeLanguage(values.Get(myBooksLanguageFilterParam)),
	}
	filter, ok := parseMyBooksFilter(values.Get(myBooksFilterParam))
	if !ok {
		return myBooksLibraryRequest{}, false
	}
	request.filter = filter
	switch values.Get("needs") {
	case "":
	case myBooksLegacyNeedsActionValue:
		request.filter = myBooksFilterNeedsAction
		request.legacyNeeds = true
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
// address or Activity is honored, so an action can return to the exact browse
// state without becoming an open redirect. An old prefixed Reading address is
// still accepted, and every Reading result is the one page.
func myBooksReturnURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == activityPath {
		// A removal from Activity returns there.
		return activityPath
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" {
		return readingPath()
	}
	returnLanguage, ok := readingPathLanguage(parsed.Path)
	if !ok {
		return readingPath()
	}
	values := parsed.Query()
	values.Del("message")
	values.Del("error")
	request, ok := parseMyBooksBrowseRequest(&url.URL{RawQuery: values.Encode()})
	if !ok {
		return readingPath()
	}
	// An old prefixed Reading address keeps its language as the filter.
	if request.languageFilter == "" {
		request.languageFilter = returnLanguage
	}
	return myBooksFilteredURL(request.settings())
}

// myBookSearchURL searches the page for the Book's title.
func myBookSearchURL(book domain.MyBook) string {
	return myBooksFilteredURL(myBooksBrowseSettings{Query: book.Book.Title})
}

// myBooksResultsURL is the page's current search and filter state.
func myBooksResultsURL(browse MyBooksBrowseState) string {
	return myBooksFilteredURL(browse.settings())
}

// myBooksClearSearchURL keeps every control except the search text.
func myBooksClearSearchURL(browse MyBooksBrowseState) string {
	settings := browse.settings()
	settings.Query = ""
	return myBooksFilteredURL(settings)
}

// myBooksFilterURL picks one segment of the status filter and keeps every
// other control.
func myBooksFilterURL(browse MyBooksBrowseState, filter myBooksFilter) string {
	settings := browse.settings()
	settings.Filter = filter
	return myBooksFilteredURL(settings)
}

// myBooksLanguageFilterURL picks one language and keeps the search, status
// filter and sort.
func myBooksLanguageFilterURL(browse MyBooksBrowseState, language string) string {
	settings := browse.settings()
	settings.LanguageFilter = language
	return myBooksFilteredURL(settings)
}

// myBooksSortToggleURL switches between the neutral title order and the
// most-readable order and keeps every other control.
func myBooksSortToggleURL(browse MyBooksBrowseState) string {
	settings := browse.settings()
	settings.MostReadable = !settings.MostReadable
	return myBooksFilteredURL(settings)
}

// myBookBucketURL names the section where a Book is listed.
func myBookBucketURL(book domain.MyBook) string {
	switch book.WorkflowBucket() {
	case domain.MyBookBucketStarted:
		return readingPath() + "#reading-started"
	case domain.MyBookBucketOnHold:
		return readingPath() + "#reading-on-hold"
	case domain.MyBookBucketToRead:
		return readingPath() + "#reading-to-read"
	case domain.MyBookBucketRead:
		return readingPath() + "#reading-read"
	default:
		return readingPath()
	}
}

// myBookMetaReadSeparator puts the row's Last read on its meta line after the
// author or the language label: the dot separates it from the identity.
func myBookMetaReadSeparator(hasAuthor, showLanguage bool) string {
	if hasAuthor || showLanguage {
		return "· "
	}
	return ""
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

// myBooksSection is one group on the Reading page: Preparing, then one per
// Reading status.
type myBooksSection struct {
	Bucket domain.MyBookBucket
	ID     string
	Label  string
	Books  []domain.MyBook
	// NotReadRecently are the section's Books that are Not read recently,
	// listed after Books under their own subheading. Only Started fills it.
	NotReadRecently []domain.MyBook
}

// myBooksPreparingSectionID anchors the Preparing section.
const myBooksPreparingSectionID = "reading-preparing"

// myBooksSections groups the visible Books into the Reading page's order:
// Preparing (the Wait group), then Started, On hold, To Read and Read for
// every Book with nothing to wait for. Books that need action are listed in
// the attention block instead, never here. The Preparing filter keeps only
// Preparing, and the Needs action filter keeps none. Started is ordered by
// Last read, most recent first, and its Books that are Not read recently
// follow the others. To Read keeps the optional most-readable sort; every
// other section keeps the store's title order.
func myBooksSections(books []domain.MyBook, browse MyBooksBrowseState) []myBooksSection {
	preparing := myBooksSection{ID: myBooksPreparingSectionID, Label: "Preparing"}
	sections := []myBooksSection{
		{Bucket: domain.MyBookBucketStarted, ID: "reading-started", Label: domain.ReadingBucketStarted.Label()},
		{Bucket: domain.MyBookBucketOnHold, ID: "reading-on-hold", Label: domain.ReadingBucketOnHold.Label()},
		{Bucket: domain.MyBookBucketToRead, ID: "reading-to-read", Label: domain.ReadingBucketToRead.Label()},
		{Bucket: domain.MyBookBucketRead, ID: "reading-read", Label: domain.ReadingBucketRead.Label()},
	}
	for _, book := range books {
		state := domain.ClassifyBookState(book, browse.Now)
		switch {
		case state.NeedsAction():
		case state.Group.Preparing():
			preparing.Books = append(preparing.Books, book)
		default:
			for i := range sections {
				if book.WorkflowBucket() == sections[i].Bucket {
					sections[i].Books = append(sections[i].Books, book)
				}
			}
		}
	}
	domain.SortMyBooksLastReadFirst(sections[0].Books)
	recent, notRecently := splitNotReadRecently(sections[0].Books, browse.Now)
	sections[0].Books, sections[0].NotReadRecently = recent, notRecently
	if browse.MostReadable {
		domain.SortMyBooksMostReadableFirst(sections[2].Books)
	}
	switch browse.Filter {
	case myBooksFilterNeedsAction:
		return nil
	case myBooksFilterPreparing:
		return []myBooksSection{preparing}
	case myBooksFilterAll:
	}
	return append([]myBooksSection{preparing}, sections...)
}

// splitNotReadRecently separates the Books Read recently at now from those
// that are Not read recently, keeping each group's order.
func splitNotReadRecently(books []domain.MyBook, now time.Time) (recent, notRecently []domain.MyBook) {
	for _, book := range books {
		if domain.IsNotReadRecently(book.LastRead, now) {
			notRecently = append(notRecently, book)
		} else {
			recent = append(recent, book)
		}
	}
	return recent, notRecently
}

// myBooksListedCount is how many Books the sections list.
func myBooksListedCount(sections []myBooksSection) int {
	total := 0
	for _, section := range sections {
		total += len(section.Books) + len(section.NotReadRecently)
	}
	return total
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
	return browse.Query != "" || browse.Filter != myBooksFilterAll || browse.LanguageFilter != ""
}

func myBooksResultAnnouncementAttributes() templ.Attributes {
	return templ.Attributes{"role": "status", "aria-live": "polite", "aria-atomic": "true"}
}

func myBooksLanguageName(browse MyBooksBrowseState) string {
	return browse.LanguageLabel
}

// myBooksMastheadMeta is the cross-language Reading page's subtitle: how many
// study languages the Started Books span and how many of them are Started.
// The languages part is left out for one language, and the line is empty
// without a Started Book (ADR 0155 §2).
func myBooksMastheadMeta(browse MyBooksBrowseState) string {
	if browse.States.Started == 0 {
		return ""
	}
	started := fmt.Sprintf("%d started", browse.States.Started)
	if browse.States.StartedLanguages < 2 {
		return started
	}
	return fmt.Sprintf("%d languages · %s", browse.States.StartedLanguages, started)
}

func myBooksBookInLanguage(browse MyBooksBrowseState, book domain.MyBook) bool {
	language := myBookStudyLanguage(book)
	if browse.LanguageFilter != "" && !strings.EqualFold(language, browse.LanguageFilter) {
		return false
	}
	return true
}

// myBooksScopeLanguageName names the language the sections are narrowed to in
// English: the language filter when one is on, otherwise the page's study
// language; empty for All.
func myBooksScopeLanguageName(browse MyBooksBrowseState) string {
	if browse.LanguageFilter != "" {
		return browse.LanguageFilterLabel
	}
	return myBooksLanguageName(browse)
}

// myBooksBrowseBooks is the page's Books in the active languages. Store-backed
// browsing already supplies exactly the page; lightweight callers such as the
// in-memory fixture store pass an unfiltered slice. The language filter narrows
// the sections in memory either way.
func myBooksBrowseBooks(browse MyBooksBrowseState, books []domain.MyBook) []domain.MyBook {
	visible := make([]domain.MyBook, 0, len(books))
	for _, book := range books {
		if myBooksBookInLanguage(browse, book) {
			visible = append(visible, book)
		}
	}
	return visible
}

// myBookNeedsAction is the status line of a Book at now that needs the
// learner's action or offers an update, read from the Book's state group so
// Book detail and Reading agree on when. A Book with nothing to do has no
// status line.
func myBookNeedsAction(book domain.MyBook, now time.Time) (string, bool) {
	state := domain.ClassifyBookState(book, now)
	if !state.NeedsAction() && state.Group != domain.BookStateUpdates {
		return "", false
	}
	return bookStateStatusLine(state.Condition), true
}

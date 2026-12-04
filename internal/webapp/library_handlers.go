package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/readingintent"
	"github.com/justin-hayes/mouseion/internal/webauth"
)

const myBooksLoadFailureMessage = "Reading could not be loaded. Try refreshing the page."

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) {
	redirect(w, r, studyLanguagePath(pageKindReading, shellViewFromContext(r.Context()).lastLanguage()))
}
func (h *Handler) library(w http.ResponseWriter, r *http.Request) {
	if redirectReadingToBookDetail(w, r) {
		return
	}
	w.Header().Add("Vary", "HX-Request-Type")
	u := user(r)
	language, languageLabel := readingPageLanguage(r.Context())
	request, ok := parseMyBooksBrowseRequest(r.URL)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if request.legacyNeeds {
		// The retired needs=action filter is now the Needs action segment.
		redirectMyBooksBrowse(w, r, myBooksFilteredURL(language, request.query, request.filter, request.mostReadable, request.languageFilter))
		return
	}
	now := h.now()
	result, states, languageOptions, showLanguageLabels, err := h.listMyBooksPage(r.Context(), u.ID, request, language, now)
	if err != nil {
		h.renderMyBooksFailure(w, r, u)
		return
	}
	books := result.Items
	browse := myBooksBrowseState(request.query, language, languageLabel, result)
	browse.Filter = request.filter
	browse.MostReadable = request.mostReadable
	browse.LanguageOptions = languageOptions
	browse.LanguageFilter = myBooksActiveLanguageFilter(request.languageFilter, languageOptions)
	if browse.LanguageFilter != "" {
		browse.LanguageFilterLabel = englishLanguageName(browse.LanguageFilter)
	}
	browse.Now = now
	browse.States = states
	browse.ShowLanguageLabels = showLanguageLabels
	browse.Jobs = h.preparingJobs(r.Context(), u.ID, books)
	// The language filter narrows the sections in memory, so the result state
	// follows what they will list without touching the page-wide counts above.
	browse.Total = len(myBooksBrowseBooks(browse, books))
	browse.TextNoMatch = request.query != "" && browse.Total == 0
	if isPartialHTMXRequest(r) {
		browse.OutOfBandFilter = browse.Enabled && browse.AllCount > 0
		render(w, r, MyBooksSections(h.csrf(w, r), books, browse))
		return
	}
	readingView, viewErr := h.buildReadingView(r.Context(), u.ID, language)
	if viewErr != nil {
		h.renderMyBooksFailure(w, r, u)
		return
	}
	browse.CurrentReading = readingView.CurrentReading
	browse.AlsoReading = readingView.AlsoReading
	browse.Remaining = readingView.Remaining
	browse.ShowLanguageLabels = readingView.ShowLanguageLabels
	allBooks := readingView.AllBooks
	// The header counts the same evidence across every language, which the
	// Reading view has already read.
	shellViewFromContext(r.Context()).primeNeedsAttention(readingView.AllBooks, now)
	browse.Onboarding = h.onboardingFor(r.Context(), u, allBooks)
	render(w, r, MyBooksPage(u, h.csrf(w, r), books, r.URL.Query().Get("message"), r.URL.Query().Get("error"), browse))
}

// readingPageLanguage is the language of the Reading page in view: the URL
// prefix on a per-language page, empty on the cross-language page at /reading.
// It never falls back to the Last study language, which Reading does not
// follow (ADR 0155 §1).
func readingPageLanguage(ctx context.Context) (language, label string) {
	view := shellViewFromContext(ctx)
	if view == nil || view.PageLanguage == "" {
		return "", ""
	}
	return view.PageLanguage, englishLanguageName(view.PageLanguage)
}

// listMyBooksPage reads every Book in the language, or in every language when
// it is empty, decorates it, and groups it by state at now; the groups do not
// depend on the search. With a search, the listed Books are the scope's Books
// that match it, decorated the same way. The page shows one section per group,
// so it never pages. showLanguageLabels reports whether the scope's Started
// Books span two or more languages, so a search never changes it.
func (h *Handler) listMyBooksPage(ctx context.Context, owner string, request myBooksLibraryRequest, language string, now time.Time) (domain.MyBooksBrowseResult, myBooksStates, []myBooksLanguageOption, bool, error) {
	all, err := h.listMyBooksMatching(ctx, owner, "", language)
	if err != nil {
		return domain.MyBooksBrowseResult{}, myBooksStates{}, nil, false, err
	}
	if err := h.loadLibraryBrowsingExtras(ctx, owner, all.Items); err != nil {
		return domain.MyBooksBrowseResult{}, myBooksStates{}, nil, false, err
	}
	states := newMyBooksStates(all.Items, now)
	// The options count every Book of the page's scope, never the search.
	languageOptions := myBooksLanguageOptions(all.Items)
	showLanguageLabels := domain.FeatureReading(startedMyBooks(all.Items), "", now).ShowLanguageLabels
	if request.query == "" {
		return all, states, languageOptions, showLanguageLabels, nil
	}
	matched, err := h.listMyBooksMatching(ctx, owner, request.query, language)
	if err != nil {
		return domain.MyBooksBrowseResult{}, myBooksStates{}, nil, false, err
	}
	decorated := make(map[string]domain.MyBook, len(all.Items))
	for _, book := range all.Items {
		decorated[book.Book.ID] = book
	}
	for i, book := range matched.Items {
		if found, ok := decorated[book.Book.ID]; ok {
			matched.Items[i] = found
		}
	}
	return matched, states, languageOptions, showLanguageLabels, nil
}

// listMyBooksMatching reads every Book in the language, or in every language
// when it is empty, that matches the search, page by page.
func (h *Handler) listMyBooksMatching(ctx context.Context, owner, query, language string) (domain.MyBooksBrowseResult, error) {
	store := h.services.Store.MyBooks
	var kept []domain.MyBook
	var result domain.MyBooksBrowseResult
	for offset := 0; ; offset += myBooksPageSize {
		page, err := store.ListMyBooksBrowse(ctx, owner, query, language, "", false, offset, myBooksPageSize)
		if err != nil {
			return domain.MyBooksBrowseResult{}, err
		}
		result = page
		kept = append(kept, page.Items...)
		if len(page.Items) == 0 || offset+myBooksPageSize >= page.Total {
			break
		}
	}
	result.Items = kept
	result.Total = len(kept)
	return result, nil
}

// myBooksLibraryRequest is the Reading browse state the query asks for.
// legacyNeeds marks the retired needs=action spelling of the Needs action
// filter.
type myBooksLibraryRequest struct {
	query          string
	filter         myBooksFilter
	legacyNeeds    bool
	mostReadable   bool
	languageFilter string
}

// loadLibraryBrowsingExtras runs the Reading reads that decorate the result
// rows: bucket status and Analysis update offers. It keeps their
// order, which the validated rows depend on.
func (h *Handler) loadLibraryBrowsingExtras(ctx context.Context, owner string, books []domain.MyBook) error {
	if err := h.annotateMyBooksToRead(ctx, owner, books); err != nil {
		return err
	}
	h.annotateAnalysisUpdates(ctx, owner, books)
	h.annotateSourceStructureUpdates(ctx, owner, books)
	return nil
}

// redirectMyBooksBrowse preserves ordinary browser redirects while asking
// HTMX to navigate the whole page instead of swapping a followed 3xx document
// into the results region.
func redirectMyBooksBrowse(w http.ResponseWriter, r *http.Request, path string) {
	if isPartialHTMXRequest(r) {
		w.Header().Set("Hx-Redirect", webauth.SafeReturnPath(path))
		w.WriteHeader(http.StatusOK)
		return
	}
	// #nosec G710 -- SafeReturnPath rejects external destinations; Reading paths are local.
	http.Redirect(w, r, webauth.SafeReturnPath(path), http.StatusSeeOther)
}

func (h *Handler) renderMyBooksFailure(w http.ResponseWriter, r *http.Request, u domain.User) {
	language, _ := readingPageLanguage(r.Context())
	retryURL := readingPath(language)
	if r.URL != nil {
		retryURL = (&url.URL{Path: retryURL, RawQuery: r.URL.RawQuery}).String()
	}
	if isPartialHTMXRequest(r) {
		renderStatus(w, r, http.StatusInternalServerError, MyBooksResultsError(myBooksLoadFailureMessage, retryURL))
		return
	}
	renderStatus(w, r, http.StatusInternalServerError, MyBooksFailurePage(u, h.csrf(w, r), myBooksLoadFailureMessage, retryURL))
}

const previouslyReadIneligibleRefusal = "Only an unstarted To Read Book can be marked previously read."

func (h *Handler) markBookPreviouslyRead(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	owner, bookID := user(r).ID, r.PathValue("id")
	language := h.bookStudyLanguage(r.Context(), owner, bookID)
	if err := h.services.Store.MyBooks.MarkBookPreviouslyRead(r.Context(), owner, bookID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, domain.ErrPreviouslyReadIneligible) {
			redirectMyBooksBrowse(w, r, readingPath(language)+"?error="+url.QueryEscape(previouslyReadIneligibleRefusal))
			return
		}
		fail(w, err)
		return
	}
	book, err := h.services.Store.MyBooks.GetBookDetail(r.Context(), owner, bookID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		fail(w, err)
		return
	}
	location := myBookBucketURL(book)
	anchor := ""
	if i := strings.Index(location, "#"); i >= 0 {
		anchor, location = location[i:], location[:i]
	}
	separator := "?"
	if strings.Contains(location, "?") {
		separator = "&"
	}
	location += separator + "message=" + url.QueryEscape("Previously read history recorded. Vocabulary was not changed.") + anchor
	redirect(w, r, location)
}

// bookStudyLanguage is the language a Book-addressed action returns to: the
// Book's own chosen language (ADR 0131), else the page's or the Last study
// language when the Book has none or cannot be read.
func (h *Handler) bookStudyLanguage(ctx context.Context, owner, bookID string) string {
	if book, err := h.services.Store.MyBooks.GetBookDetail(ctx, owner, bookID); err == nil {
		if language := myBookStudyLanguage(book); language != "" {
			return language
		}
	}
	return fallbackBookLanguage(ctx)
}

// fallbackBookLanguage is the language for a Book-addressed action whose Book
// has no chosen language: the page's, else the Last study language.
func fallbackBookLanguage(ctx context.Context) string {
	view := shellViewFromContext(ctx)
	if language := view.pageLanguageOrEmpty(); language != "" {
		return language
	}
	return view.lastLanguage()
}

func myBooksBrowseState(query string, language, languageLabel string, result domain.MyBooksBrowseResult) MyBooksBrowseState {
	return MyBooksBrowseState{
		Enabled:       true,
		Query:         query,
		Language:      language,
		LanguageLabel: languageLabel,
		AllCount:      result.AllCount,
		ScopeTotal:    result.ScopeTotal,
		Total:         result.Total,
		TextNoMatch:   query != "" && result.Total == 0,
	}
}

func (h *Handler) removeBookFromMyBooks(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	owner, bookID := user(r).ID, r.PathValue("id")
	book, err := h.services.Store.MyBooks.GetBookDetail(r.Context(), owner, bookID)
	// A retried removal may no longer have an active Reading detail. The
	// store still decides whether the Book exists and can be removed.
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		fail(w, err)
		return
	}
	hasDetail := err == nil
	returnTo := myBooksReturnURL(r.FormValue("return_to"), removedBookLanguage(r.Context(), book, hasDetail))
	err = h.services.Store.MyBooks.RemoveBookFromMyBooks(r.Context(), owner, bookID)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		http.NotFound(w, r)
		return
	case err != nil:
		fail(w, err)
		return
	}
	notice := "Removed from Reading. Its analysis and history are unchanged."
	switch {
	case book.ReadingUnit != nil && book.ReadingUnit.Withdrawn:
		notice += " This Reading unit is no longer in the Catalog, so it can't be added back."
	case hasDetail:
		notice += " The Catalog can add it back."
	}
	myBooksRedirectWithNotice(w, r, returnTo, notice)
}

var errReadingIntentAnalysisUnavailable = errors.New("reading intent: To Read analysis is not configured")

// unavailableClassicalPreparation stands in for a deployment with no
// preparation seam. The move still starts no job.
type unavailableClassicalPreparation struct{}

func (unavailableClassicalPreparation) SubmitClassicalPreparation(context.Context, string, string) (analysis.ClassicalPreparationHandle, error) {
	return analysis.ClassicalPreparationHandle{}, readingintent.ErrPreparationUnavailable
}

// unavailableEPUBAcquisition stands in for a deployment with no acquisition
// queue. A Book that needs a source cannot start preparation.
type unavailableEPUBAcquisition struct{}

func (unavailableEPUBAcquisition) SubmitEPUBAcquisition(context.Context, string, string) (analysis.EPUBAcquisitionHandle, error) {
	return analysis.EPUBAcquisitionHandle{}, readingintent.ErrAcquisitionUnavailable
}

// unavailableAnalysis stands in for a deployment with no analysis seam.
type unavailableAnalysis struct{}

func (unavailableAnalysis) SubmitReadingBookAnalysis(context.Context, string, string, string) (analysis.Handle, error) {
	return analysis.Handle{}, errReadingIntentAnalysisUnavailable
}

// readingIntentModule returns the module the server composed. A handler without
// one, as in a test that replaces a service before moving, composes the real
// module over its live services so the replacement is observed.
func (h *Handler) readingIntentModule() (*readingintent.Module, error) {
	if h.services.ReadingIntent != nil {
		return h.services.ReadingIntent, nil
	}
	classicalPreparation := h.services.ClassicalPreparation
	if classicalPreparation == nil {
		classicalPreparation = unavailableClassicalPreparation{}
	}
	var analysisService readingintent.Analysis = unavailableAnalysis{}
	if h.services.Analysis != nil {
		analysisService = h.services.Analysis
	}
	epubAcquisition := h.services.EPUBAcquisition
	if epubAcquisition == nil {
		epubAcquisition = unavailableEPUBAcquisition{}
	}
	preparation, err := readingintent.NewPreparation(readingintent.PreparationConfig{
		Classical:       classicalPreparation,
		Analysis:        analysisService,
		EPUBAcquisition: epubAcquisition,
	})
	if err != nil {
		return nil, err
	}
	return readingintent.New(readingintent.Config{
		Books:       h.services.Store.MyBooks,
		Preparation: preparation,
	})
}

func myBooksRedirectWithNotice(w http.ResponseWriter, r *http.Request, returnTo, text string) {
	separator := "?"
	if strings.Contains(returnTo, "?") {
		separator = "&"
	}
	redirect(w, r, returnTo+separator+"message="+url.QueryEscape(text))
}

// removedBookLanguage is the language a removal returns to, taken from the Book
// the handler already loaded.
func removedBookLanguage(ctx context.Context, book domain.MyBook, hasDetail bool) string {
	if hasDetail {
		if language := myBookStudyLanguage(book); language != "" {
			return language
		}
	}
	return fallbackBookLanguage(ctx)
}

// preparingJobs reads the preparation job rows of the listed Books that are
// being prepared, by Book id. A read failure leaves the rows without a
// percent rather than failing the page.
func (h *Handler) preparingJobs(ctx context.Context, owner string, books []domain.MyBook) map[string][]domain.BookPreparationJob {
	if h.services.Store.Jobs == nil {
		return nil
	}
	now := h.now()
	preparing := false
	for _, book := range books {
		if domain.ClassifyBookState(book, now).Group.Preparing() {
			preparing = true
			break
		}
	}
	if !preparing {
		return nil
	}
	rows, err := h.services.Store.Jobs.ListBookPreparationJobs(ctx, owner)
	if err != nil {
		return nil
	}
	byBook := map[string][]domain.BookPreparationJob{}
	for _, row := range rows {
		key := activityJobKey(row)
		byBook[key] = append(byBook[key], row)
	}
	return byBook
}

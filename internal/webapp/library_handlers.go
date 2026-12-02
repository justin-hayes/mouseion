package webapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/classical"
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
	activeLanguage, activeLanguageLabel := activeStudyLanguageForContext(r.Context())
	request, ok := parseMyBooksBrowseRequest(r.URL)
	if !ok {
		http.NotFound(w, r)
		return
	}
	result, err := h.listMyBooksPage(r.Context(), u.ID, request, activeLanguage)
	if err != nil {
		h.renderMyBooksFailure(w, r, u)
		return
	}
	books := result.Items
	if activeLanguage == "" {
		books = nil
		result.Total = 0
	}
	browse := myBooksBrowseState(request.query, activeLanguage, activeLanguageLabel, result)
	browse.NeedsAction = request.needsAction
	browse.MostReadable = request.mostReadable
	if err = h.loadLibraryBrowsingExtras(r.Context(), u.ID, books); err != nil {
		h.renderMyBooksFailure(w, r, u)
		return
	}
	if isPartialHTMXRequest(r) {
		render(w, r, MyBooksSections(h.csrf(w, r), books, browse))
		return
	}
	if activeLanguage != "" {
		readingView, viewErr := h.buildReadingView(r.Context(), u.ID, activeLanguage)
		if viewErr != nil {
			h.renderMyBooksFailure(w, r, u)
			return
		}
		browse.CurrentReading = readingView.CurrentReading
	}
	render(w, r, MyBooksPage(u, h.csrf(w, r), books, r.URL.Query().Get("message"), r.URL.Query().Get("error"), browse))
}

// listMyBooksPage reads every matching Book in the language and applies the
// needs-action filter, whose evidence the store pages cannot filter on. The
// page shows one section per bucket, so it never pages.
func (h *Handler) listMyBooksPage(ctx context.Context, owner string, request myBooksLibraryRequest, language string) (domain.MyBooksBrowseResult, error) {
	store := h.services.Store.MyBooks
	var kept []domain.MyBook
	var result domain.MyBooksBrowseResult
	for offset := 0; ; offset += myBooksPageSize {
		page, err := store.ListMyBooksBrowse(ctx, owner, request.query, language, "", false, offset, myBooksPageSize)
		if err != nil {
			return domain.MyBooksBrowseResult{}, err
		}
		result = page
		pageKept, err := h.keptMyBooksFromPage(ctx, owner, request, page.Items)
		if err != nil {
			return domain.MyBooksBrowseResult{}, err
		}
		kept = append(kept, pageKept...)
		if len(page.Items) == 0 || offset+myBooksPageSize >= page.Total {
			break
		}
	}
	result.Items = kept
	result.Total = len(kept)
	return result, nil
}

// keptMyBooksFromPage keeps one browse page's Books: only those with a status
// line when the needs-action filter is on, every one of them otherwise.
func (h *Handler) keptMyBooksFromPage(ctx context.Context, owner string, request myBooksLibraryRequest, books []domain.MyBook) ([]domain.MyBook, error) {
	if !request.needsAction {
		return books, nil
	}
	if err := h.loadLibraryBrowsingExtras(ctx, owner, books); err != nil {
		return nil, err
	}
	needing := make([]domain.MyBook, 0, len(books))
	for _, book := range books {
		if _, needs := myBookNeedsAction(book); needs {
			needing = append(needing, book)
		}
	}
	return needing, nil
}

// myBooksLibraryRequest is the Reading browse state the /library query asks for.
type myBooksLibraryRequest struct {
	query        string
	needsAction  bool
	mostReadable bool
}

// loadLibraryBrowsingExtras runs the Reading reads that decorate the result
// rows: disposition annotations and Analysis update offers. It keeps their
// order, which the validated rows depend on.
func (h *Handler) loadLibraryBrowsingExtras(ctx context.Context, owner string, books []domain.MyBook) error {
	if err := h.annotateMyBooksWithDisposition(ctx, owner, books); err != nil {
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
	language, _ := activeStudyLanguageForContext(r.Context())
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
		if errors.Is(err, domain.ErrBookIsCurrentReading) {
			redirectMyBooksBrowse(w, r, readingPath(language)+"?error="+url.QueryEscape(catalogueReadCurrentReadingRefusal))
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
		StartedCount:  result.StartedCount,
		OnHoldCount:   result.OnHoldCount,
		ToReadCount:   result.ToReadCount,
		ReadCount:     result.ReadCount,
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
	case errors.Is(err, domain.ErrBookIsCurrentReading):
		myBooksRedirectWithNotice(w, r, returnTo, "This Book is your current reading. Finish or end the reading before removing it from Reading.")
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

func (h *Handler) moveBookToRead(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	owner := user(r).ID
	bookID := r.PathValue("id")
	language := h.bookStudyLanguage(r.Context(), owner, bookID)
	expectedRevision, ok := expectedDispositionRevision(r)
	if !ok {
		redirect(w, r, myBooksFilteredURL(language, "", false, false)+"?error="+url.QueryEscape("This Reading form is out of date. Refresh Reading and try again."))
		return
	}
	intent, err := h.readingIntentModule()
	if err != nil {
		fail(w, err)
		return
	}
	outcome, err := intent.Move(r.Context(), owner, bookID, expectedRevision)
	if err != nil {
		fail(w, err)
		return
	}
	if outcome.Kind == readingintent.OutcomeNotFound {
		http.NotFound(w, r)
		return
	}
	message := moveToReadMessage(outcome)
	queryParam := "message"
	// A stale form is the only move outcome reported as an error notice.
	if outcome.Kind == readingintent.OutcomeStaleRevision {
		queryParam = "error"
	}
	location := myBooksFilteredURL(language, "", false, false)
	separator := "?"
	if strings.Contains(location, "?") {
		separator = "&"
	}
	redirect(w, r, location+separator+queryParam+"="+url.QueryEscape(message)+"#reading-to-read")
}

// moveToReadMessage maps a reading-intent outcome to the learner-facing
// sentence. The module returns no text of its own; an EPUB Book reports the
// same plain confirmation whether acquisition was queued now or is in progress.
func moveToReadMessage(outcome readingintent.Outcome) string {
	switch outcome.Kind {
	case readingintent.OutcomeStaleRevision:
		return "This Book's decision changed in another tab. No changes were made; refresh Reading and try again."
	case readingintent.OutcomeAlreadyCurrent:
		return "Book moved to To Read. Analysis is already current."
	case readingintent.OutcomeJobQueued:
		switch {
		case outcome.Route == readingintent.RouteClassical:
			return fmt.Sprintf("Book moved to To Read. Preparation job #%d submitted.", outcome.JobNumber)
		case outcome.Acquisition:
			return "Book moved to To Read. " + epubPreparationConfirmation
		default:
			return fmt.Sprintf("Book moved to To Read. Analysis job #%d submitted.", outcome.JobNumber)
		}
	case readingintent.OutcomeLegacyRows:
		return classical.LegacyRowsReason
	case readingintent.OutcomeWithdrawnDefinition:
		return classicalWithdrawnRefusal
	case readingintent.OutcomeSourceRefused:
		return classicalSourceMismatchRefusal
	case readingintent.OutcomeCouldNotStart:
		if outcome.Route == readingintent.RouteClassical {
			return "Book moved to To Read, but preparation could not start. Retry analysis from Reading when ready."
		}
		return "Book moved to To Read, but analysis could not start. Retry analysis from Reading when ready."
	case readingintent.OutcomeNoUsableEPUBUnits:
		return "Book moved to To Read, but the current source has no usable EPUB units. The To Read status is retained; analysis is unavailable."
	case readingintent.OutcomePreparationUnavailable:
		return "Book moved to To Read."
	default:
		// A real move with nothing to submit, and an unchanged Book, keep the
		// familiar confirmation.
		return "Book moved to To Read."
	}
}

var errReadingIntentAnalysisUnavailable = errors.New("reading intent: To Read analysis is not configured")

// unavailableClassicalPreparation stands in for a deployment with no
// preparation seam. The move still changes disposition and starts no job.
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

func (unavailableAnalysis) SubmitToReadBookAnalysis(context.Context, string, string, string) (analysis.Handle, error) {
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
		Books:           h.services.Store.MyBooks,
		CurrentReadings: h.services.Store.Reading,
		Dispositions:    h.services.Store.MyBooks,
		Preparation:     preparation,
	})
}

func expectedDispositionRevision(r *http.Request) (int64, bool) {
	if err := r.ParseForm(); err != nil {
		return 0, false
	}
	revision, err := strconv.ParseInt(r.FormValue("expected_revision"), 10, 64)
	return revision, err == nil && revision > 0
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

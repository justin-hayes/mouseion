package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMyBooksOffersPreviouslyReadOnlyOnToReadBooks(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	ctx := t.Context()
	current, err := store.GetCurrentReadingAcrossLanguages(ctx, fixtures.OwnerID)
	require.NoError(t, err)
	currentRefusal := readingTestRequest(t, h, "/library/books/"+current.BookID+"/previously-read", url.Values{"csrf_token": {csrf}}, cookies)
	assert.Equal(t, http.StatusSeeOther, currentRefusal.Code)
	assert.Contains(t, currentRefusal.Header().Get("Location"), "/reading?error=")
	assert.Contains(t, currentRefusal.Header().Get("Location"), url.QueryEscape(previouslyReadIneligibleRefusal))

	page := catalogPage(t, h, cookies, "/reading")
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	started := myBookRowHTML(t, body, "fixture-route-match")
	assert.NotContains(t, started, "Mark as previously read", "a Started Book is not To Read")
	unstarted := myBookRowHTML(t, body, "fixture-route-tie-a")
	assert.Contains(t, unstarted, "Mark as previously read")

	for _, bookID := range []string{"fixture-route-match", "fixture-read-history"} {
		response := readingTestRequest(t, h, "/library/books/"+bookID+"/previously-read", url.Values{"csrf_token": {csrf}}, cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code, bookID)
		assert.Contains(t, response.Header().Get("Location"), "error=", "an ineligible Book gets page feedback: %s", bookID)
	}
	startedDetail, err := store.GetBookDetail(ctx, fixtures.OwnerID, "fixture-route-match")
	require.NoError(t, err)
	assert.Zero(t, startedDetail.CompletionCount, "a refused assertion records no history")
}

type failingPreviouslyReadStore struct{ *fixtures.Store }

func (f failingPreviouslyReadStore) MarkBookPreviouslyRead(context.Context, string, string, time.Time) error {
	return errors.New("previously read write failed")
}

func TestMyBooksPreviouslyReadWriteFailureIsAServerError(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.MyBooks = failingPreviouslyReadStore{Store: fixtures.NewStore()}
	})
	response := readingTestRequest(t, h, "/library/books/"+fixtures.BookID+"/previously-read", url.Values{"csrf_token": {csrf}}, cookies)
	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

// recordingPreviouslyReadStore records the completion time the handler passes.
type recordingPreviouslyReadStore struct {
	*fixtures.Store
	at time.Time
}

func (r *recordingPreviouslyReadStore) MarkBookPreviouslyRead(ctx context.Context, owner, bookID string, at time.Time) error {
	r.at = at
	return r.Store.MarkBookPreviouslyRead(ctx, owner, bookID, at)
}

func TestMyBooksPreviouslyReadRecordsTheInjectedClockTime(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.February, 3, 4, 5, 6, 0, time.UTC)
	recording := &recordingPreviouslyReadStore{Store: fixtures.NewStore()}
	h, cookies, csrf, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Clock = func() time.Time { return now }
		services.Store.MyBooks = recording
	})
	response := readingTestRequest(t, h, "/library/books/fixture-route-tie-a/previously-read", url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.True(t, now.Equal(recording.at), "recorded at %v, want the handler's clock time %v", recording.at, now)
}

func myBookRowHTML(t *testing.T, body, bookID string) string {
	t.Helper()
	start := strings.Index(body, `id="book-row-`+bookID+`"`)
	require.NotEqual(t, -1, start, "Reading row for %s is missing", bookID)
	row := body[start:]
	end := strings.Index(row, "</li>")
	require.NotEqual(t, -1, end, "Reading row for %s is unterminated", bookID)
	return row[:end]
}

func TestReadingRowsShowLastReadFromDeviceVisits(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	page := catalogPage(t, h, cookies, "/reading")
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()

	withVisits := myBookRowHTML(t, body, fixtures.BookID)
	assert.Contains(t, withVisits, "data-last-read", "a Started Book read on a Device shows when it was read")

	withoutVisits := myBookRowHTML(t, body, "fixture-route-match")
	assert.NotContains(t, withoutVisits, "data-last-read", "a Started Book never read on a Device shows no time")
}

func TestMyBooksMetadataOnlyGridItemExposesOnlySupportedActions(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{Book: domain.Book{ID: "metadata-book", OwnerID: "owner", Title: "A book without an EPUB", LanguageTag: "de"}, ReadingBucket: domain.ReadingBucketToRead}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", []domain.MyBook{book}, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))
	html := output.String()
	assert.NotContains(t, html, "Reading Journey")
	assert.NotContains(t, html, "Primary Goal")
	if main := strings.Index(html, "<main"); main >= 0 {
		html = html[main:]
	}
	for _, want := range []string{"A book without an EPUB", "No cover available", `aria-hidden="true"`, "More actions"} {
		assert.Contains(t, html, want, "metadata-only Reading item missing %q: %s", want, html)
	}
	assert.NotContains(t, html, "Remove from Reading", "Reading no longer removes a Book")
	assert.NotContains(t, html, `action="/library/books/metadata-book/remove"`)
	assert.NotContains(t, html, "Refresh metadata", "metadata-only Reading item still exposed the retired refresh action: %s", html)
	assert.Contains(t, html, `href="/books/metadata-book"`, "metadata-only Reading row missing its Book detail link: %s", html)
	row := html
	if start := strings.Index(row, `aria-labelledby="book-title-metadata-book"`); start >= 0 {
		row = row[start:]
		if end := strings.Index(row, "</li>"); end >= 0 {
			row = row[:end+len("</li>")]
		}
	}
	for _, forbidden := range []string{"Not acquired / metadata only", "Review scope", "Prepare deck", "View analysis result", "Start analysis", `action="/books/metadata-book/analyze"`, "coverage", "current reading", "Analysis evidence"} {
		assert.NotContains(t, row, forbidden, "metadata-only Reading item exposed unsupported state or action %q: %s", forbidden, row)
	}
}

func TestMyBookMarginEvidenceUsesOnlyPresentCurrentEvidence(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		book domain.MyBook
		want string
		omit string
	}{
		{name: "metadata only is neutral", book: domain.MyBook{}, omit: "0%"},
		{name: "analysis running", book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Signals: testRunning}}, want: "Analysis running."},
		{name: "failed", book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Signals: testFailed}}, want: "Analysis failed."},
		{name: "dependency parsing unavailable", book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Signals: domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunFailed, FailureCode: domain.BookPreparationCodeDependencyParsingUnavailable}}}, want: "Analysis failed because dependency parsing is unavailable."},
		{name: "analysis interrupted", book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Signals: domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunFailed, FailureCode: domain.BookPreparationCodeAnalysisInterrupted}}}, want: "The analysis was interrupted."},
		{name: "cancelled", book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Signals: testCancelled}}, want: "Analysis cancelled."},
		{name: "stale", book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Signals: testStale}}, want: "Analysis out of date."},
		{name: "unavailable", book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Signals: testNoContent}}, want: "Content unavailable."},
		{name: "not analysed", book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ContentRevisionID: "revision", ContentSnapshotID: "snapshot"}, Signals: testNotAnalyzed}}, want: "Not analysed yet."},
		{name: "coverage with next band gap", book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Signals: testAnalyzed}, CoverageMatureTokens: 974, CoverageTotalTokens: 1000}, omit: "with words in study"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := myBookMarginEvidence(tt.book, time.Time{})
			if tt.want != "" {
				assert.Contains(t, got, tt.want)
			}
			if tt.omit != "" {
				assert.NotContains(t, strings.ToLower(got), strings.ToLower(tt.omit))
			}
		})
	}
}

func TestMyBookMarginEvidenceShowsLatestCompletionForReadBucket(t *testing.T) {
	t.Parallel()
	completedAt := time.Date(2026, time.August, 2, 0, 0, 0, 0, time.UTC)
	book := domain.MyBook{
		ReadingBucket:      domain.ReadingBucketRead,
		CompletionCount:    1,
		LatestCompletionAt: &completedAt,
	}
	assert.Equal(t, "Finished 2 Aug 2026.", myBookMarginEvidence(book, time.Time{}))
}

func TestReanalysisMarginNoteNamesTheFailureReason(t *testing.T) {
	t.Parallel()
	shadowed := func(code domain.BookPreparationCode) domain.BookEvidenceClassification {
		return domain.BookEvidenceClassification{Phase: domain.PhaseAnalyzed, Run: domain.RunFailed, FailureCode: code}
	}
	assert.Equal(t, "Re-analysis failed. Dependency parsing is unavailable.", reanalysisMarginNote(shadowed(domain.BookPreparationCodeDependencyParsingUnavailable), time.Time{}))
	assert.Equal(t, "Re-analysis failed. The analysis was interrupted.", reanalysisMarginNote(shadowed(domain.BookPreparationCodeAnalysisInterrupted), time.Time{}))
	assert.Equal(t, "Re-analysis failed.", reanalysisMarginNote(shadowed(domain.BookPreparationCodeAnalysisFailed), time.Time{}))
}

func TestMyBookEvidenceRecoveryHonorsToReadAndCurrentReadingPolicy(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{
		ReadingBucket: domain.ReadingBucketToRead,
		Acquired: &domain.SourceMaterialSummary{
			Signals: testFailed,
			Source:  domain.SourceMaterial{ContentRevisionID: "revision", ContentSnapshotID: "snapshot"},
		},
	}
	assert.Equal(t, "Retry analysis", myBookEvidenceRecovery(book))
	book.ReadingBucket = domain.ReadingBucketRead
	book.CompletionCount = 1
	assert.Equal(t, "Retry analysis", myBookEvidenceRecovery(book), "failed evidence on a Read Book offers the ordinary retry")
	assert.Equal(t, "/reading/books/book/reanalyze", myBookEvidenceRecoveryURL(domain.MyBook{Book: domain.Book{ID: "book"}, ReadingBucket: domain.ReadingBucketRead, CompletionCount: 1}))
	book.ReadingBucket = domain.ReadingBucketToRead
	book.IsCurrentReading = true
	assert.Equal(t, "Retry analysis", myBookEvidenceRecovery(book), "the Current reading may retry its own analysis")
	book.IsCurrentReading = false
	book.Acquired.Signals = testCancelled
	assert.Equal(t, "Start again", myBookEvidenceRecovery(book), "a cancelled analysis starts again")
	book.Acquired.Signals = testNotAnalyzed
	book.Acquired.Signals = testNoContent
	assert.Equal(t, "Retry acquisition", myBookEvidenceRecovery(book), "either missing content identity makes content unavailable")
}

func TestMyBooksReadFailureOffersRetryRecovery(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{
		Book:            domain.Book{ID: "read-failed", OwnerID: "owner", Title: "Read failure"},
		ReadingBucket:   domain.ReadingBucketRead,
		CompletionCount: 1,
		Acquired: &domain.SourceMaterialSummary{
			Source:  domain.SourceMaterial{ContentRevisionID: "revision", ContentSnapshotID: "snapshot"},
			Signals: testFailed,
		},
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", []domain.MyBook{book}, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))
	html := output.String()
	assert.Contains(t, html, "Analysis failed.")
	assert.Contains(t, html, "Retry analysis")
	assert.Contains(t, html, `action="/reading/books/read-failed/reanalyze"`)
	assert.NotContains(t, html, `name="expected_revision"`)
}

func TestMyBooksOffersNoRemoveActionOnTheCurrentReading(t *testing.T) {
	t.Parallel()
	current := domain.MyBook{Book: domain.Book{ID: "current-book", OwnerID: "owner", Title: "Current book"}, IsCurrentReading: true}
	other := domain.MyBook{Book: domain.Book{ID: "other-book", OwnerID: "owner", Title: "Other book"}, ReadingBucket: domain.ReadingBucketToRead}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", []domain.MyBook{current, other}, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))
	html := output.String()
	assert.NotContains(t, html, "Remove from Reading", "Reading no longer removes a Book")
	assert.NotContains(t, html, `action="/library/books/current-book/remove"`)
	assert.NotContains(t, html, `action="/library/books/other-book/remove"`)
}

func TestMyBooksReadingActionHidesAddForExistingMember(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{
		Book:          domain.Book{ID: "journey-book", OwnerID: "owner", Title: "Journey book"},
		ReadingBucket: domain.ReadingBucketToRead,
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", []domain.MyBook{book}, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))
	html := output.String()
	assert.False(t, strings.Contains(html, `action="/reading/books/journey-book/to-read"`) || strings.Contains(html, "Move to To Read"), "existing To Read book still exposed add action: %s", html)
	assert.Contains(t, html, "To Read")
	assert.Contains(t, html, `<span class="status-pill status-pill--neutral"><span class="status-pill__dot" aria-hidden="true"></span>To Read</span>`)
	assert.NotContains(t, html, `<span aria-hidden="true">●</span>`)
	assert.NotContains(t, html, "View in Reading", "Reading is not a page")
	assert.NotContains(t, html, `href="/reading?`)
	assert.NotContains(t, html, `href="/reading/`)
}

func TestMyBooksReadingActionHidesAddForCurrentReading(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{
		Book:             domain.Book{ID: "goal-book", OwnerID: "owner", Title: "Goal book"},
		ReadingBucket:    domain.ReadingBucketStarted,
		IsCurrentReading: true,
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", []domain.MyBook{book}, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))
	html := output.String()
	assert.False(t, strings.Contains(html, `action="/reading/books/goal-book/to-read"`) || strings.Contains(html, "Move to To Read"), "current reading still exposed add action: %s", html)
	assert.Contains(t, html, "Started")
	assert.Contains(t, html, `<span class="status-pill status-pill--blue"><span class="status-pill__dot" aria-hidden="true"></span>Started</span>`)
	assert.NotContains(t, html, `href="/reading?`)
	assert.NotContains(t, html, `href="/reading/`)
	assert.NotContains(t, html, "To Read")
}

func TestAnalyzedMyBookShowsCurrentResultWithoutDuplicateStartAction(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{
		Book:          domain.Book{ID: "analyzed-book", OwnerID: "owner", Title: "Analyzed book"},
		ReadingBucket: domain.ReadingBucketToRead,
		Acquired: &domain.SourceMaterialSummary{
			Source:        domain.SourceMaterial{ID: "source-analyzed-book", MediaType: "application/epub+zip", ContentRevisionID: "revision", ContentSnapshotID: "snapshot"},
			Signals:       testAnalyzed,
			AnalysisRunID: "run-analyzed-book",
			CorpusID:      "corpus-analyzed-book",
		},
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", []domain.MyBook{book}, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))
	html := output.String()
	assert.True(t, !strings.Contains(html, `href="/reading?`) && !strings.Contains(html, `href="/reading/`) && strings.Contains(html, `href="/books/analyzed-book"`) && !strings.Contains(html, "View analysis result") && !strings.Contains(html, `action="/books/analyzed-book/analyze"`), "analyzed Journey member exposed an invalid Reading action or link: %s", html)
	assert.NotContains(t, html, "Analysis evidence")
}

func TestAnalyzedNonReadingMyBookKeepsEvidenceWithoutLink(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{
		Book: domain.Book{ID: "analyzed-outside-journey", OwnerID: "owner", Title: "Analyzed outside Journey"},
		Acquired: &domain.SourceMaterialSummary{
			Source:        domain.SourceMaterial{ID: "source-analyzed-outside-journey", MediaType: "application/epub+zip", ContentRevisionID: "revision", ContentSnapshotID: "snapshot"},
			Signals:       testAnalyzed,
			AnalysisRunID: "run-analyzed-outside-journey",
			CorpusID:      "corpus-analyzed-outside-journey",
		},
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", []domain.MyBook{book}, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))
	html := output.String()
	assert.False(t, strings.Contains(html, "Analysis evidence") || strings.Contains(html, `href="/reading/analyzed-outside-journey"`) || strings.Contains(html, "View analysis result"), "analyzed non-member Reading item exposed an invalid link or state: %s", html)
}

func TestMyBooksRowRendersCanonicalBookTitle(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{
		Book: domain.Book{ID: "canonical-book", OwnerID: "owner", Title: "Refreshed catalogue title", Author: "Catalogue author"},
		Acquired: &domain.SourceMaterialSummary{
			Source: domain.SourceMaterial{ID: "source-canonical-book", Title: "Acquisition-internal title"},
		},
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", []domain.MyBook{book}, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))
	html := output.String()
	assert.Contains(t, html, "Refreshed catalogue title", "Reading omitted canonical Book title: %s", html)
	assert.Contains(t, html, `<span class="library-book__author">Catalogue author</span>`)
	assert.NotContains(t, html, "Acquisition-internal title", "Reading rendered acquisition-internal title: %s", html)
}

func TestMyBooksOmitsEvidenceAndAcquisitionState(t *testing.T) {
	t.Parallel()
	states := []domain.BookEvidenceState{
		domain.BookUnavailable,
		domain.BookNotAcquired,
		domain.BookAcquiredUnassessed,
		domain.BookAnalyzed,
		domain.BookStale,
	}
	books := make([]domain.MyBook, 0, len(states))
	for i, state := range states {
		book := domain.MyBook{Book: domain.Book{ID: "book-" + string(rune('a'+i)), OwnerID: "owner", Title: "Book " + string(rune('A'+i)), LanguageTag: "de"}}
		if state != domain.BookNotAcquired {
			signals := testNotAnalyzed
			revision := "revision"
			if state == domain.BookUnavailable {
				revision = ""
				signals = testNoContent
			}
			if state == domain.BookAnalyzed {
				signals = testAnalyzed
			}
			if state == domain.BookStale {
				signals = testStale
			}
			book.Acquired = &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "source-" + book.Book.ID, OwnerID: "owner", Title: book.Book.Title, Language: "de", MediaType: "application/epub+zip", ContentRevisionID: revision, ContentSnapshotID: "snapshot"}, BookID: book.Book.ID, Signals: signals}
		}
		books = append(books, book)
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", books, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))
	html := output.String()
	for _, label := range []string{"Unavailable", "Not acquired", "Ready to analyze", "Analysis not started", "Analyzed", "Stale analysis", "current reading", "Next action", "Analysis evidence"} {
		assert.NotContains(t, html, label)
	}
	assert.False(t, strings.Contains(html, "Start analysis") || strings.Contains(html, `/analyze`), "Reading rows exposed an explicit analysis action: %s", html)
}

func TestMyBooksListUsesNativeListAndStablePresentationStates(t *testing.T) {
	t.Parallel()
	books := []domain.MyBook{
		{Book: domain.Book{ID: "available", OwnerID: "owner", Title: "A very long title that remains fully visible", Author: "An author with a name long enough to wrap in a narrow grid item"}, Cover: domain.BookCover{State: domain.BookCoverAvailable, Width: 600, Height: 900}, ReadingBucket: domain.ReadingBucketToRead},
		{Book: domain.Book{ID: "pending", OwnerID: "owner", Title: "Pending cover"}, Cover: domain.BookCover{State: domain.BookCoverPending}},
		{Book: domain.Book{ID: "unavailable", OwnerID: "owner", Title: "Unavailable cover"}, Cover: domain.BookCover{State: domain.BookCoverUnavailable}},
		{Book: domain.Book{ID: "none", OwnerID: "owner", Title: "No advertised cover"}},
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", books, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))
	html := output.String()

	assert.Contains(t, html, `<ul class="library-books" role="list">`)
	assert.NotContains(t, html, `class="resource-card library-book"`)
	assert.Equal(t, 4, strings.Count(html, `class="library-book"`))
	assert.NotContains(t, html, `role="grid"`)
	assert.NotContains(t, html, `aria-rowindex`)
	for _, label := range []string{"Cover pending", "Cover unavailable", "No cover available"} {
		assert.Contains(t, html, label)
	}
	assert.Contains(t, html, `src="/books/available/cover"`)
	assert.Contains(t, html, `width="600" height="900" loading="lazy"`)
	assert.Contains(t, html, "An author with a name long enough to wrap in a narrow grid item")
	for _, forbidden := range []string{"Analysis evidence", "Not acquired", "current reading", "Next action", "Ready to analyze"} {
		assert.NotContains(t, html, forbidden)
	}

	start := strings.Index(html, `id="book-row-available"`)
	require.GreaterOrEqual(t, start, 0)
	end := strings.Index(html[start:], "</li>")
	require.Positive(t, end)
	item := html[start : start+end]
	for _, content := range []string{`<div class="library-book__identity-link"`, "A very long title that remains fully visible", "An author with a name", "To Read"} {
		assert.Contains(t, item, content)
	}
	assert.NotContains(t, item, "More actions", "a To Read Book with no language tag has no action to offer")
	assert.Equal(t, 1, strings.Count(item, `class="library-book__identity-link"`), "cover and title must share one identity link")
	assert.Less(t, strings.Index(item, `class="book-cover-media"`), strings.Index(item, "A very long title"))
	assert.Less(t, strings.Index(item, "A very long title"), strings.Index(item, "An author with a name"))
	assert.Less(t, strings.Index(item, "An author with a name"), strings.Index(item, "To Read"))
	assert.NotContains(t, item, "View in Reading", "Reading is not a page")
}

func TestMyBooksBrowseResultsOmitUnfilteredCountAndRedundantHeading(t *testing.T) {
	t.Parallel()
	state := MyBooksBrowseState{Enabled: true, LanguageLabel: "German", AllCount: 2, ScopeTotal: 2, Total: 2}
	books := []domain.MyBook{
		{Book: domain.Book{ID: "book-one", OwnerID: "owner", Title: "One", LanguageTag: "de"}},
		{Book: domain.Book{ID: "book-two", OwnerID: "owner", Title: "Two", LanguageTag: "de"}},
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", books, "", "", state).Render(context.Background(), &output))
	html := output.String()
	resultsStart := strings.Index(html, `<section id="library-results"`)
	require.GreaterOrEqual(t, resultsStart, 0)
	results := html[resultsStart:]
	assert.NotContains(t, results, "books found", "unfiltered browsing does not need a redundant result count")
	assert.NotContains(t, results, `<h2 id="library-books-heading"`)
	assert.Contains(t, results, `aria-label="Reading results"`)

	state.Query = "missing"
	state.Total = 0
	state.TextNoMatch = true
	output.Reset()
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", nil, "", "", state).Render(context.Background(), &output))
	assert.Contains(t, output.String(), "No Books in German match")
}

func TestMyBooksRowsShowCanonicalBucketStatusAsAStatusPill(t *testing.T) {
	t.Parallel()
	books := []domain.MyBook{
		{Book: domain.Book{ID: "current", OwnerID: "owner", Title: "Current"}, ReadingBucket: domain.ReadingBucketStarted, IsCurrentReading: true},
		{Book: domain.Book{ID: "to-read", OwnerID: "owner", Title: "To Read"}, ReadingBucket: domain.ReadingBucketToRead},
		{Book: domain.Book{ID: "on-hold", OwnerID: "owner", Title: "On hold"}, ReadingBucket: domain.ReadingBucketOnHold},
		{Book: domain.Book{ID: "read", OwnerID: "owner", Title: "Read"}, ReadingBucket: domain.ReadingBucketRead, CompletionCount: 1},
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", books, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))
	html := output.String()
	for label, tone := range map[string]PillTone{"Started": PillBlue, "To Read": PillNeutral, "On hold": PillNeutral, "Read": PillGreen} {
		assert.Contains(t, html, `<span class="status-pill status-pill--`+string(tone)+`"><span class="status-pill__dot" aria-hidden="true"></span>`+label+`</span>`)
	}
	assert.NotContains(t, html, "Set Aside")
	assert.NotContains(t, html, "Paused", "On hold is never called Paused")
	assert.NotContains(t, html, "status-badge", "the row's state is a Status pill")
	assert.NotContains(t, html, "Disposition:")
	assert.NotContains(t, html, `<span aria-hidden="true">●</span>`)
}

func TestMyBooksEmptyOnboardingGuidesConnectionLanguageAndSync(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", nil, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))
	html := output.String()
	for _, want := range []string{"Find your first Book", "Reading holds the Books you choose", `href="/catalogs">Browse the Catalog</a>`} {
		assert.Contains(t, html, want, "empty Reading onboarding missing %q: %s", want, html)
	}
	assert.False(t, strings.Contains(html, "Add books") || strings.Contains(html, "Add a book"), "empty Reading onboarding exposed retired acquisition wording: %s", html)
}

func TestMyBooksEmptyAncientGreekStateLinksToTheCatalog(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	browse := MyBooksBrowseState{Enabled: true, LanguageLabel: "Ancient Greek", AllCount: 0}
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", nil, "", "", browse).Render(context.Background(), &output))
	html := output.String()
	for _, want := range []string{"Find your first Book", `href="/catalogs">Browse the Catalog</a>`} {
		assert.Contains(t, html, want, "empty Ancient Greek Reading state missing %q: %s", want, html)
	}
}

func TestUpstreamBrowserRoutesAreRetired(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	for _, route := range []string{"/catalog", "/opds/browse", "/opds/language", "/opds/search", "/library/books/book-id"} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, route, nil)
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		h.ServeHTTP(response, r)
		assert.Equal(t, http.StatusNotFound, response.Code, route)
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/library/books/book-id", nil)
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	assert.Equal(t, http.StatusNotFound, response.Code)
}

func TestBookDetailServesAnyBookInMyBooksAndStandaloneAnalysisRoutesAreRetired(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := readingFixtureSession(t)
	for _, path := range []string{"/books/fixture-empty", "/books/fixture-book", "/books/fixture-failed"} {
		response := performReadingRequest(t, h, http.MethodGet, path, nil, cookies)
		assert.Equal(t, http.StatusOK, response.Code, path)
		assert.Contains(t, response.Body.String(), `id="book-detail-analysis"`, path)
	}
	assert.Equal(t, http.StatusNotFound, performReadingRequest(t, h, http.MethodGet, "/books/no-such-book", nil, cookies).Code)
	assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/books/fixture-empty/analyze", url.Values{"csrf_token": {csrf}}, cookies).Code)
	assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/books/fixture-metadata-only/refresh", url.Values{"csrf_token": {csrf}}, cookies).Code)
	assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/books/fixture-book/deck/preparations", url.Values{"csrf_token": {csrf}}, cookies).Code)
}

func TestCompletedAnalysisCompatibilityRouteRedirectsToReadingEntry(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/books/fixture-route-tie-a/analyses/fixture-route-tie-a-run", nil)
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/reading#book-row-fixture-route-tie-a", response.Header().Get("Location"))
	request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/books/fixture-route-tie-a/analyses/old-run", nil)
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response = httptest.NewRecorder()
	h.ServeHTTP(response, request)
	assert.Equal(t, http.StatusNotFound, response.Code)
}

func TestRetiredMetadataRefreshRouteIsUnsupported(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := readingFixtureSession(t)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		request := httptest.NewRequestWithContext(t.Context(), method, "/library/books/fixture-metadata-only/refresh", strings.NewReader(url.Values{"csrf_token": {csrf}}.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for _, cookie := range cookies {
			request.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		h.ServeHTTP(response, request)
		assert.Equal(t, http.StatusNotFound, response.Code, "retired refresh route answered %s with %d", method, response.Code)
	}
}

func TestMyBookMarginEvidenceShowsRegisteredReadingUnit(t *testing.T) {
	t.Parallel()
	registered := domain.MyBook{
		Book:        domain.Book{ID: "greek", Title: "Anabasis", Author: "Xenophon", LanguageTag: "grc"},
		ReadingUnit: &domain.BookReadingUnit{EditionLabel: "Marchant 1904"},
	}
	assert.Equal(t, notPreparedYetNote, myBookMarginEvidence(registered, time.Time{}), "unprepared registered Book is called out")
	assert.Equal(t, "Marchant 1904", myBookEditionLabel(registered))
	assert.Empty(t, myBookEditionLabel(domain.MyBook{Book: domain.Book{ID: "ordinary", Title: "Ordinary"}}), "ordinary Book shows no edition")
	assert.Empty(t, myBookMarginEvidence(domain.MyBook{Book: domain.Book{ID: "ordinary", Title: "Ordinary"}}, time.Time{}), "ordinary metadata-only Book stays neutral")
}

func TestMyBookRowRendersRegisteredEditionAndPreparation(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{
		Book:        domain.Book{ID: "greek", Title: "Anabasis", Author: "Xenophon", LanguageTag: "grc"},
		ReadingUnit: &domain.BookReadingUnit{EditionLabel: "Marchant 1904"},
	}
	var output bytes.Buffer
	require.NoError(t, MyBookRow("csrf", book, time.Time{}, nil, false, nil).Render(context.Background(), &output))
	html := output.String()
	for _, want := range []string{"Anabasis", ">Xenophon</span>", "Marchant 1904", notPreparedYetNote} {
		assert.Contains(t, html, want, "registered Reading row missing %q: %s", want, html)
	}
}

func TestMyBooksTellsTwoEditionsOfOneWorkApartAsOrdinaryRows(t *testing.T) {
	t.Parallel()
	edition := func(id, label string) domain.MyBook {
		return domain.MyBook{
			Book: domain.Book{ID: id, OwnerID: "owner", Title: "Anabasis", LanguageTag: "grc"},
			ReadingUnit: &domain.BookReadingUnit{
				WorkKey: "xenophon-anabasis", WorkTitle: "Anabasis", WorkAuthor: "Xenophon", EditionLabel: label,
			},
			ReadingBucket: domain.ReadingBucketToRead,
		}
	}
	books := []domain.MyBook{edition("edition-a", "Perseus edition"), edition("edition-b", "Oxford edition")}
	state := MyBooksBrowseState{Enabled: true, AllCount: 2, ScopeTotal: 2, Total: 2}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", books, "", "", state).Render(context.Background(), &output))
	body := output.String()

	first := myBookRowHTML(t, body, "edition-a")
	second := myBookRowHTML(t, body, "edition-b")
	t.Run("each row names its own Edition", func(t *testing.T) {
		require.Contains(t, first, "Perseus edition")
		require.NotContains(t, first, "Oxford edition")
		require.Contains(t, second, "Oxford edition")
	})
	t.Run("no row offers Remove", func(t *testing.T) {
		require.NotContains(t, first, "Remove from Reading")
		require.NotContains(t, second, "Remove from Reading")
		require.NotContains(t, first, `action="/library/books/edition-a/remove"`)
		require.NotContains(t, second, `action="/library/books/edition-b/remove"`)
	})
	t.Run("no grouped Work surface", func(t *testing.T) {
		require.NotContains(t, body, "library-work")
		require.NotContains(t, body, "Books in")
	})
}

func TestMyBookRowShowsReadyCoverageAsFigures(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{
		Book:                  domain.Book{ID: "ready", OwnerID: "owner", Title: "Ready", LanguageTag: "de"},
		Acquired:              &domain.SourceMaterialSummary{Signals: testAnalyzed},
		ReadingBucket:         domain.ReadingBucketStarted,
		CoverageMatureTokens:  974,
		CoverageInStudyTokens: 981,
		CoverageTotalTokens:   1000,
	}
	var output bytes.Buffer
	require.NoError(t, MyBookRow("csrf", book, time.Time{}, nil, false, nil).Render(context.Background(), &output))
	html := output.String()
	requireInOrder(t, html,
		`status-pill--blue`,
		`<p class="library-book__coverage numeric" data-coverage><strong class="library-book__mature">97.4%</strong> Mature · <strong class="library-book__in-study">0.7%</strong> in study</p>`,
		`<p class="library-book__gap numeric">16 more words to reach 99%</p>`,
	)
	assert.NotContains(t, html, "library-book__evidence", "ready coverage is figures, not an evidence sentence")
	assert.NotContains(t, html, "of running words Mature")
	assert.Empty(t, myBookMarginEvidence(book, time.Time{}), "ready coverage is figures on Book detail too, never a sentence")
}

func TestMyBookRowWithoutCoverageShowsNoFigures(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{
		Book:          domain.Book{ID: "updating", OwnerID: "owner", Title: "Updating", LanguageTag: "de"},
		Acquired:      &domain.SourceMaterialSummary{Signals: testAnalyzed},
		ReadingBucket: domain.ReadingBucketToRead,
	}
	var output bytes.Buffer
	require.NoError(t, MyBookRow("csrf", book, time.Time{}, nil, false, nil).Render(context.Background(), &output))
	html := output.String()
	assert.Contains(t, html, `<p class="library-book__evidence">Coverage updating.</p>`)
	assert.NotContains(t, html, "data-coverage")
	assert.NotContains(t, html, "0.0%", "missing counts are never drawn as zero")
	assert.NotContains(t, html, "comprehension-bar")
}

func TestMyBookRowShowsHowFarItIsRead(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{
		Book:            domain.Book{ID: "reading", OwnerID: "owner", Title: "Reading"},
		ReadingBucket:   domain.ReadingBucketStarted,
		ReadingPosition: &domain.ReadingPosition{Fraction: 0.42},
	}
	var output bytes.Buffer
	require.NoError(t, MyBookRow("csrf", book, time.Time{}, nil, false, nil).Render(context.Background(), &output))
	html := output.String()
	requireInOrder(t, html,
		`data-reading-position="42"><strong>42%</strong> read</p>`,
		`<span class="simple-progress" aria-hidden="true"><span class="simple-progress__fill" style="width:42.000%;"></span></span>`,
	)
}

func TestMyBookRowShowsLastReadOnlyOnStartedRows(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.February, 10, 18, 0, 0, 0, time.UTC)
	lastRead := now.Add(-3 * time.Minute)
	render := func(book domain.MyBook) string {
		var output bytes.Buffer
		require.NoError(t, MyBookRow("csrf", book, now, nil, false, nil).Render(context.Background(), &output))
		return output.String()
	}
	started := func(lastRead *time.Time) domain.MyBook {
		return domain.MyBook{
			Book:          domain.Book{ID: "started", OwnerID: "owner", Title: "Started"},
			ReadingBucket: domain.ReadingBucketStarted,
			LastRead:      lastRead,
		}
	}
	t.Run("a Started row with a Last read says when it was read", func(t *testing.T) {
		html := render(started(&lastRead))
		require.Contains(t, html, "data-last-read")
		require.Contains(t, html, `read <time datetime="2026-02-10T17:57:00Z"`)
		require.Contains(t, html, ">3 minutes ago</time>")
	})
	t.Run("a Started row without one shows no time", func(t *testing.T) {
		html := render(started(nil))
		require.NotContains(t, html, "data-last-read")
		require.NotContains(t, html, "minutes ago")
	})
	t.Run("a row outside Started is unchanged", func(t *testing.T) {
		book := started(&lastRead)
		book.ReadingBucket = domain.ReadingBucketOnHold
		html := render(book)
		require.NotContains(t, html, "data-last-read")
		require.NotContains(t, html, "minutes ago")
	})
	t.Run("a Preparing row is unchanged", func(t *testing.T) {
		book := started(&lastRead)
		book.Book.LanguageTag = "grc"
		book.ReadingUnit = &domain.BookReadingUnit{WorkTitle: "Preparing Work"}
		book.ClassicalPreparation = &domain.ClassicalPreparationStatus{State: domain.ClassicalPreparationQueued}
		html := render(book)
		require.NotContains(t, html, "data-last-read")
		require.NotContains(t, html, "minutes ago")
	})
}

func TestMyBookRowMoreActionsIsANativeMenu(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{Book: domain.Book{ID: "menu-book", OwnerID: "owner", Title: "Menu book", LanguageTag: "de"}, ReadingBucket: domain.ReadingBucketToRead}
	var output bytes.Buffer
	require.NoError(t, MyBookRow("csrf", book, time.Time{}, nil, false, nil).Render(context.Background(), &output))
	html := output.String()
	requireInOrder(t, html,
		`<details class="more-actions row-menu"><summary class="row-menu__trigger">`,
		`<span class="sr-only">More actions for Menu book</span></summary>`,
		`<div class="more-actions__body row-menu__panel">`,
		`<summary>Mark as previously read</summary>`,
	)
	assert.NotContains(t, html, `role="menu"`, "a native disclosure, not an ARIA menu without its keyboard pattern")
	assert.NotContains(t, html, "Remove from Reading", "Reading no longer removes a Book")
}

func TestMyBookRowOmitsMoreActionsWhenItHasNone(t *testing.T) {
	t.Parallel()
	book := domain.MyBook{Book: domain.Book{ID: "started-book", OwnerID: "owner", Title: "Started book", LanguageTag: "de"}, ReadingBucket: domain.ReadingBucketStarted}
	require.False(t, book.CanMarkPreviouslyRead())
	var output bytes.Buffer
	require.NoError(t, MyBookRow("csrf", book, time.Time{}, nil, false, nil).Render(context.Background(), &output))
	html := output.String()
	assert.NotContains(t, html, "library-book__actions", "an empty disclosure wrapper is not rendered")
	assert.NotContains(t, html, "More actions", "a row with no action offers no menu")
}

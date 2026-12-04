package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubbedMyBooksBrowse is the browse page a stubbed store serves: the given
// Books, filtered to the requested language and disposition.
func stubbedMyBooksBrowse(books []domain.MyBook, language, disposition string) domain.MyBooksBrowseResult {
	var items []domain.MyBook
	toRead := 0
	for _, book := range books {
		if language != "" && book.Book.LanguageTag != language {
			continue
		}
		if book.WorkflowBucket() == domain.MyBookBucketToRead {
			toRead++
		}
		if disposition == "" || string(book.WorkflowBucket()) == disposition {
			items = append(items, book)
		}
	}
	return domain.MyBooksBrowseResult{
		Items: items, Total: len(items), ScopeTotal: len(items), AllCount: len(books),
	}
}

type readingChooserInsights struct{ fixtures.Insights }

func (i readingChooserInsights) Coverage(ctx context.Context, owner, corpusID string) (domain.AnalysisCoverage, error) {
	if corpusID == "fixture-route-tie-a-corpus" {
		return domain.AnalysisCoverage{}, nil
	}
	return i.Insights.Coverage(ctx, owner, corpusID)
}

func TestReanalyzeReportsAnUnclassifiedFailureAsAnError(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := readingFixtureSession(t)
	requireHandler(t, h).services.Analysis = nil

	response := readingTestRequest(t, h, "/reading/books/fixture-route-match/reanalyze", url.Values{"csrf_token": {csrf}}, cookies)

	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Contains(t, response.Header().Get("Location"), "/reading?error="+url.QueryEscape(analysisCouldNotStartMessage))
}

func TestCurrentReadingPageRetiresLifecycleRoutes(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := readingFixtureSession(t)
	handler, ok := h.(*Handler)
	require.True(t, ok)
	handler.services.AnalysisInsights = fixtures.Insights{}
	readingRequest := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/reading", nil)
	for _, cookie := range cookies {
		readingRequest.AddCookie(cookie)
	}
	readingPage := httptest.NewRecorder()
	h.ServeHTTP(readingPage, readingRequest)
	require.Equal(t, http.StatusOK, readingPage.Code)
	assert.NotContains(t, readingPage.Body.String(), "End current reading", "End is retired")
	assert.NotContains(t, readingPage.Body.String(), "Set aside this Book")
	assert.NotContains(t, readingPage.Body.String(), "Stop reading for now")
	assert.NotContains(t, readingPage.Body.String(), `expected_current_snapshot_id`, "no lifecycle action carries a commitment token")
	assert.NotContains(t, readingPage.Body.String(), `expected_current_book_id`)
	assert.NotContains(t, readingPage.Body.String(), `action="/reading/finish"`, "Finish is retired")
	assert.NotContains(t, readingPage.Body.String(), `action="/goal/finish"`)

	switchPage := getAs(t, h, "/de/reading/switch", cookies)
	require.Equal(t, http.StatusSeeOther, switchPage.Code, "Switch is no longer a page")
	assert.Equal(t, "/reading", switchPage.Header().Get("Location"))

	for _, path := range []string{"/reading/finish", "/reading/end", "/reading/set-aside", "/reading/stop"} {
		retired := readingTestRequest(t, h, path, url.Values{"csrf_token": {csrf}}, cookies)
		assert.Equal(t, http.StatusNotFound, retired.Code, path)
	}
}
func TestLegacyCurrentReadingMutationsAreRejectedWithoutChangingCurrentReading(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	currentBefore, err := store.GetCurrentReadingAcrossLanguages(context.Background(), fixtures.OwnerID)
	require.NoError(t, err)

	legacyRequests := []struct {
		path string
		form url.Values
	}{
		{"/goal/books/fixture-route-match", url.Values{"csrf_token": {csrf}, "expected_goal_book_id": {fixtures.BookID}}},
		{"/goal/clear", url.Values{"csrf_token": {csrf}, "expected_goal_book_id": {fixtures.BookID}}},
		{"/goal/finish", url.Values{"csrf_token": {csrf}, "expected_goal_book_id": {fixtures.BookID}}},
	}
	for _, test := range legacyRequests {
		response := readingTestRequest(t, h, test.path, test.form, cookies)
		assert.Equalf(t, http.StatusNotFound, response.Code, "legacy mutation %s should be retired", test.path)
	}

	currentAfter, err := store.GetCurrentReadingAcrossLanguages(context.Background(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, currentBefore, currentAfter)
}

func TestRetiredReadingSwitchAndLibraryAddressesRedirectToReadingKeepingTheStudyLanguage(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)

	unauthenticated := httptest.NewRecorder()
	h.ServeHTTP(unauthenticated, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/reading", nil))
	assert.Equal(t, http.StatusUnauthorized, unauthenticated.Code)

	switchPage := getAs(t, h, "/de/reading/switch", cookies)
	assert.Equal(t, http.StatusSeeOther, switchPage.Code)
	assert.Equal(t, "/reading", switchPage.Header().Get("Location"))

	for path, want := range map[string]string{
		"/de/library":                     "/reading?language=de",
		"/it/library?error=Nothing+moved": "/reading?language=it&error=Nothing+moved",
		"/de/library?message=Read+it":     "/reading?language=de&message=Read+it",
		"/de/reading":                     "/reading?language=de",
	} {
		response := getAs(t, h, path, cookies)
		assert.Equal(t, http.StatusMovedPermanently, response.Code, path)
		assert.Equal(t, want, response.Header().Get("Location"), path)
	}
	assert.Equal(t, http.StatusOK, getAs(t, h, "/reading", cookies).Code, "the one Reading page serves directly")

	unprefixed := getAs(t, h, "/library", cookies)
	require.Equal(t, http.StatusMovedPermanently, unprefixed.Code)
	assert.Equal(t, "/reading", unprefixed.Header().Get("Location"), "the retired unprefixed address drops to the one page")
}

// chooserEvidenceBooks supplies the chooser's candidates and a read failure that
// the real store cannot produce on demand.
type chooserEvidenceBooks struct {
	*fixtures.Store
	books []domain.MyBook
	err   error
}

func (b chooserEvidenceBooks) ListMyBooksWithEvidence(context.Context, string) ([]domain.MyBook, error) {
	return b.books, b.err
}

// chooserReadyCandidate is an eligible To Read Book whose analysis is published
// and whose corpus is known, so the chooser reads coverage for it.
func chooserReadyCandidate() domain.MyBook {
	return domain.MyBook{
		Book:          domain.Book{ID: "book-1", OwnerID: fixtures.OwnerID, Title: "book-1", LanguageState: domain.LanguageChosen, LanguageTag: "de"},
		ReadingBucket: domain.ReadingBucketToRead,
		Acquired: &domain.SourceMaterialSummary{
			Source:        domain.SourceMaterial{MediaType: "application/epub+zip", ContentRevisionID: "revision", ContentSnapshotID: "snapshot"},
			AnalysisRunID: "run", CorpusID: "corpus-book-1", Signals: testAnalyzed,
		},
	}
}

func (b chooserEvidenceBooks) ListMyBooksBrowse(_ context.Context, _, _, language, disposition string, _ bool, _, _ int) (domain.MyBooksBrowseResult, error) {
	return stubbedMyBooksBrowse(b.books, language, disposition), b.err
}

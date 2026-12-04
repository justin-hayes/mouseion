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
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func browseBook(id string, bucket domain.ReadingBucket, title string) domain.MyBook {
	return domain.MyBook{
		Book:          domain.Book{ID: id, OwnerID: "owner", Title: title, LanguageState: domain.LanguageChosen, LanguageTag: "de"},
		ReadingBucket: bucket,
	}
}

func TestMyBooksPageShowsEverySectionInOrder(t *testing.T) {
	t.Parallel()
	books := []domain.MyBook{
		browseBook("to-read", domain.ReadingBucketToRead, "To read"),
		browseBook("started", domain.ReadingBucketStarted, "Started"),
		browseBook("on-hold", domain.ReadingBucketOnHold, "On hold"),
		browseBook("read", domain.ReadingBucketRead, "Read book"),
	}
	state := MyBooksBrowseState{
		Enabled: true, Language: "de", LanguageLabel: "German", AllCount: 4, ScopeTotal: 4, Total: 4,
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", books, "", "", state).Render(context.Background(), &output))
	html := output.String()

	for _, want := range []string{
		`id="library-results"`, `data-focus-id="library-results"`,
		`id="reading-started"`, `>Started <span aria-hidden="true">·</span> <span class="numeric">1</span></h2>`,
		`id="reading-on-hold"`, `>On hold <span aria-hidden="true">·</span> <span class="numeric">1</span></h2>`,
		`id="reading-to-read"`, `>To Read <span aria-hidden="true">·</span> <span class="numeric">1</span></h2>`,
		`id="reading-read"`, `>Read <span aria-hidden="true">·</span> <span class="numeric">1</span></h2>`,
		`href="/books/started"`, `href="/books/on-hold"`,
	} {
		assert.Contains(t, html, want, "browse markup missing %q: %s", want, html)
	}
	for _, order := range [][2]string{
		{`id="reading-started"`, `id="reading-on-hold"`},
		{`id="reading-on-hold"`, `id="reading-to-read"`},
		{`id="reading-to-read"`, `id="reading-read"`},
	} {
		first, second := strings.Index(html, order[0]), strings.Index(html, order[1])
		require.NotEqual(t, -1, first, html)
		require.NotEqual(t, -1, second, html)
		assert.Less(t, first, second, "sections are out of order: %s", html)
	}
	for _, forbidden := range []string{`class="library-filters"`, `aria-label="Reading tabs"`, `library-paging`} {
		assert.NotContains(t, html, forbidden, "retired browse control remains: %s", html)
	}
}

func TestMyBooksStartedSectionOrdersByLastRead(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.February, 10, 18, 0, 0, 0, time.UTC)
	readAt := func(age time.Duration) *time.Time {
		value := now.Add(-age)
		return &value
	}
	books := []domain.MyBook{
		browseBook("started-old", domain.ReadingBucketStarted, "Old"),
		browseBook("started-never", domain.ReadingBucketStarted, "Never read"),
		browseBook("started-recent", domain.ReadingBucketStarted, "Recent"),
	}
	books[0].LastRead = readAt(3 * time.Hour)
	books[2].LastRead = readAt(2 * time.Minute)

	state := MyBooksBrowseState{
		Enabled: true, Language: "de", LanguageLabel: "German", AllCount: 3, ScopeTotal: 3, Total: 3, Now: now,
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", books, "", "", state).Render(context.Background(), &output))
	html := output.String()

	requireInOrder(t, html,
		`id="book-row-started-recent"`,
		`id="book-row-started-old"`,
		`id="book-row-started-never"`,
	)
}

func TestMyBooksStartedSectionListsNotReadRecentlyApart(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.February, 10, 18, 0, 0, 0, time.UTC)
	lastRead := func(age time.Duration) *time.Time {
		value := now.Add(-age)
		return &value
	}
	recent := browseBook("started-recent", domain.ReadingBucketStarted, "Recent")
	recent.LastRead = lastRead(2 * time.Hour)
	edge := browseBook("started-edge", domain.ReadingBucketStarted, "Edge")
	edge.LastRead = lastRead(domain.NotReadRecentlyWindow)
	old := browseBook("started-old", domain.ReadingBucketStarted, "Old")
	old.LastRead = lastRead(domain.NotReadRecentlyWindow + time.Hour)
	never := browseBook("started-never", domain.ReadingBucketStarted, "Never read")
	current := testReadingBook("started-old", "Old", testNoContent)
	state := MyBooksBrowseState{
		Enabled: true, Language: "de", LanguageLabel: "German", AllCount: 4, ScopeTotal: 4, Total: 4,
		Now: now, CurrentReading: &current,
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", []domain.MyBook{old, never, recent, edge}, "", "", state).Render(context.Background(), &output))
	html := output.String()

	subheading := `<h3 id="reading-started-not-read-recently-heading" class="library-section__subheading">Not read recently <span aria-hidden="true">·</span> <span class="numeric">2</span></h3>`
	assert.Contains(t, html, `>Started <span aria-hidden="true">·</span> <span class="numeric">4</span></h2>`, "the Started heading counts every Started Book")
	assert.Contains(t, html, subheading)
	requireInOrder(t, html,
		`id="primary-goal-section"`,
		`id="book-row-started-recent"`,
		`id="book-row-started-edge"`,
		subheading,
		`id="book-row-started-old"`,
		`id="book-row-started-never"`,
	)
	assert.Less(t, strings.Index(html, `id="primary-goal-section"`), strings.Index(html, subheading),
		"the old Current reading still has its hero above the books")
}

func TestMyBooksStartedSectionOmitsNotReadRecentlyWhenAllAreRecent(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.February, 10, 18, 0, 0, 0, time.UTC)
	lastRead := func(age time.Duration) *time.Time {
		value := now.Add(-age)
		return &value
	}
	first := browseBook("started-first", domain.ReadingBucketStarted, "First")
	first.LastRead = lastRead(time.Hour)
	second := browseBook("started-second", domain.ReadingBucketStarted, "Second")
	second.LastRead = lastRead(2 * time.Hour)
	state := MyBooksBrowseState{
		Enabled: true, Language: "de", LanguageLabel: "German", AllCount: 2, ScopeTotal: 2, Total: 2, Now: now,
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", []domain.MyBook{second, first}, "", "", state).Render(context.Background(), &output))
	html := output.String()

	assert.NotContains(t, html, "reading-started-not-read-recently-heading")
	assert.NotContains(t, html, "Not read recently")
	requireInOrder(t, html, `id="book-row-started-first"`, `id="book-row-started-second"`)
}

func TestMyBooksBrowseControlsRenderSearchWithoutPaging(t *testing.T) {
	t.Parallel()
	books := []domain.MyBook{browseBook("de-book", domain.ReadingBucketToRead, "De book")}
	state := MyBooksBrowseState{Enabled: true, Language: "de", LanguageLabel: "German", AllCount: 4, Total: 2, Query: "book"}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", books, "", "", state).Render(context.Background(), &output))
	html := output.String()
	for _, want := range []string{
		`role="search"`, `method="get"`, `label class="sr-only" for="library-search-query">Search Reading`,
		`type="search" name="q"`, `class="btn btn-outline" type="submit">Search</button>`,
		`hx-push-url="true"`, `hx-target="#library-results"`, `href="/books/de-book"`,
	} {
		assert.Contains(t, html, want, "browse markup missing %q: %s", want, html)
	}
	for _, forbidden := range []string{"Page 1 of", "library-paging", `name="disposition"`, `name="history"`} {
		assert.NotContains(t, html, forbidden, "retired browse control remains %q: %s", forbidden, html)
	}
}

func TestMyBooksBrowseNoMatchStatesPreserveTheRightFilters(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		state MyBooksBrowseState
		wants []string
	}{
		{name: "text", state: MyBooksBrowseState{Enabled: true, Query: "missing title", Language: "de", LanguageLabel: "German", AllCount: 3, TextNoMatch: true}, wants: []string{"No Books in German match “missing title”", "Clear search", `href="/de/reading"`}},
		{name: "collection", state: MyBooksBrowseState{Enabled: true, Language: "de", LanguageLabel: "German", AllCount: 3}, wants: []string{"No Books in Reading in German.", `href="/catalogs"`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", nil, "", "", tc.state).Render(context.Background(), &output))
			html := output.String()
			for _, want := range tc.wants {
				assert.Contains(t, html, want, "no-match markup missing %q: %s", want, html)
			}
			main := html[strings.Index(html, `<main`):strings.Index(html, `</main>`)]
			assert.Equal(t, 1, strings.Count(main, `role="status"`), "no-match state should have one scoped live region: %s", html)
		})
	}
}

// A GET form submit replaces its action's query string with the fields it
// carries, so the segmented filter and sort travel as hidden fields.
func TestMyBooksSearchFormCarriesFiltersWithoutJavaScript(t *testing.T) {
	t.Parallel()
	state := MyBooksBrowseState{Enabled: true, Language: "de", LanguageLabel: "German", AllCount: 2, Filter: myBooksFilterNeedsAction, MostReadable: true}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", nil, "", "", state).Render(context.Background(), &output))
	html := output.String()
	start := strings.Index(html, `<form class="library-search"`)
	require.GreaterOrEqual(t, start, 0, html)
	form := html[start : start+strings.Index(html[start:], "</form>")]
	assert.Contains(t, form, `action="/de/reading"`)
	assert.Contains(t, form, `hx-get="/de/reading"`)
	assert.Contains(t, form, `<input type="hidden" name="filter" value="needs-action">`)
	assert.Contains(t, form, `<input type="hidden" name="sort" value="readable">`)
	assert.NotContains(t, form, `name="disposition"`)
	assert.NotContains(t, form, `name="history"`)
}

func TestMyBooksBrowseRequestKeepsOnlySearchAndFilters(t *testing.T) {
	t.Parallel()
	request, ok := parseMyBooksBrowseRequest(&url.URL{RawQuery: "q=+title+&language=de&page=-4&disposition=to_read&history=read"})
	require.True(t, ok)
	assert.Equal(t, "title", request.query)
	assert.Equal(t, myBooksFilterAll, request.filter)
	assert.False(t, request.mostReadable)

	request, ok = parseMyBooksBrowseRequest(&url.URL{RawQuery: "q=title&needs=action&sort=readable"})
	require.True(t, ok)
	assert.Equal(t, "title", request.query)
	assert.Equal(t, myBooksFilterNeedsAction, request.filter)
	assert.True(t, request.legacyNeeds)
	assert.True(t, request.mostReadable)

	for _, raw := range []string{"needs=invalid", "sort=invalid"} {
		_, ok = parseMyBooksBrowseRequest(&url.URL{RawQuery: raw})
		assert.False(t, ok, "unknown control %q is unsupported", raw)
	}
}

type browseRecordingStore struct {
	*fixtures.Store
	result   persistence.MyBooksBrowseResult
	err      error
	owner    string
	query    string
	language string
	offset   int
	limit    int
}

func (s *browseRecordingStore) ListMyBooksBrowse(_ context.Context, owner, query, language, _ string, _ bool, offset, limit int) (persistence.MyBooksBrowseResult, error) {
	s.owner, s.query, s.language, s.offset, s.limit = owner, query, language, offset, limit
	return s.result, s.err
}

func TestLibraryHandlerUsesRequestAppropriateErrorRepresentationAndPreservesVary(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		partial bool
	}{
		{name: "full page"},
		{name: "partial", partial: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, cookies, _, fixtureStore := readingFixtureSession(t)
			handler := requireHandler(t, h)
			store := &browseRecordingStore{Store: fixtureStore, err: errors.New("read failed")}
			handler.services.Store = storeDependencies(store)
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/reading?q=Dampf", nil)
			if tc.partial {
				request.Header.Set("Hx-Request-Type", "partial")
			}
			for _, cookie := range cookies {
				request.AddCookie(cookie)
			}
			response := httptest.NewRecorder()
			response.Header().Add("Vary", "Accept-Encoding")
			handler.ServeHTTP(response, request)

			assert.Equal(t, http.StatusInternalServerError, response.Code)
			assert.Equal(t, "text/html; charset=utf-8", response.Header().Get("Content-Type"))
			vary := strings.Join(response.Header().Values("Vary"), ",")
			assert.Contains(t, vary, "Accept-Encoding")
			assert.Contains(t, vary, "HX-Request-Type")
			assert.Contains(t, response.Body.String(), "Try again")
			if tc.partial {
				assert.Contains(t, response.Body.String(), `<section id="library-results"`)
				assert.NotContains(t, response.Body.String(), "<!doctype html>")
			} else {
				assert.Contains(t, response.Body.String(), "<!doctype html>")
			}
			assert.Contains(t, response.Body.String(), `href="/de/reading?q=Dampf"`)
		})
	}
}

func TestLibraryHandlerParsesBrowseState(t *testing.T) {
	t.Parallel()
	h, cookies, _, fixtureStore := readingFixtureSession(t)
	handler := requireHandler(t, h)
	store := &browseRecordingStore{Store: fixtureStore, result: persistence.MyBooksBrowseResult{
		Items: []domain.MyBook{browseBook("book-1", domain.ReadingBucketToRead, "Book 1")},
		Total: 1, ScopeTotal: 1, AllCount: 1,
	}}
	handler.services.Store = storeDependencies(store)

	request := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		response.Header().Add("Vary", "Accept-Encoding")
		handler.ServeHTTP(response, r)
		return response
	}

	response := request("/de/reading?q=%20Dampf%20")
	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, "Dampf", store.query)
	assert.Equal(t, fixtures.OwnerID, store.owner)
	vary := strings.Join(response.Header().Values("Vary"), ",")
	assert.Contains(t, vary, "HX-Request-Type")
	assert.Contains(t, vary, "Accept-Encoding")
	assert.Contains(t, response.Body.String(), `id="reading-to-read"`)

	crossLanguage := request("/reading?language=it&q=Dampf")
	assert.Equal(t, http.StatusOK, crossLanguage.Code, "the cross-language page serves the request directly")
	assert.Equal(t, "Dampf", store.query)
}

func TestMyBooksMastheadMetaCountsStartedBooksAcrossLanguages(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		states myBooksStates
		want   string
	}{
		{"no Started Book", myBooksStates{}, ""},
		{"one language leaves the languages out", myBooksStates{Started: 1, StartedLanguages: 1}, "1 started"},
		{"several languages", myBooksStates{Started: 5, StartedLanguages: 3}, "3 languages · 5 started"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, myBooksMastheadMeta(MyBooksBrowseState{States: tt.states}))
		})
	}
}

func TestReadingPageLanguageReadsOnlyThePagePrefix(t *testing.T) {
	t.Parallel()
	view := &shellView{LastLanguage: "de", PageLanguage: "it"}
	ctx := context.WithValue(context.Background(), shellViewContextKey{}, view)
	language, label := readingPageLanguage(ctx)
	assert.Equal(t, "it", language)
	assert.Equal(t, "Italian", label)

	view.PageLanguage = ""
	language, label = readingPageLanguage(ctx)
	assert.Empty(t, language, "the cross-language page has no language")
	assert.Empty(t, label)

	language, label = readingPageLanguage(context.Background())
	assert.Empty(t, language)
	assert.Empty(t, label)
}

func TestLibraryHandlerNeverOffersRetiredMetadataRefresh(t *testing.T) {
	t.Parallel()
	h, cookies, _, fixtureStore := readingFixtureSession(t)
	handler := requireHandler(t, h)
	store := &browseRecordingStore{Store: fixtureStore, result: persistence.MyBooksBrowseResult{
		Items: []domain.MyBook{
			browseBook("fixture-metadata-only", domain.ReadingBucketToRead, "Linked metadata"),
			browseBook("no-alias", domain.ReadingBucketToRead, "Unlinked metadata"),
		},
		Total: 2, ScopeTotal: 2, AllCount: 2,
	}}
	handler.services.Store = storeDependencies(store)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/reading", nil)
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	assert.Equal(t, http.StatusOK, response.Code)
	html := response.Body.String()
	assert.Contains(t, html, `id="book-row-fixture-metadata-only"`, "metadata-only rows missing: %s", html)
	assert.Contains(t, html, `id="book-row-no-alias"`, "metadata-only rows missing: %s", html)
	assert.NotContains(t, html, "Refresh metadata")
	assert.NotContains(t, html, "/refresh")
}

func TestEmptyMyBooksLeadsToTheCatalog(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	state := MyBooksBrowseState{Enabled: true}
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", nil, "", "", state).Render(context.Background(), &output))
	html := output.String()
	assert.Contains(t, html, "Find your first Book", "empty Reading state lost its Catalog path: %s", html)
	assert.Contains(t, html, `href="/catalogs">Browse the Catalog</a>`, "empty Reading state lost its Catalog path: %s", html)
}

func TestLibraryHandlerOmitsRetiredLanguageView(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	handler := requireHandler(t, h)
	request := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, r)
		return response
	}

	handler.services.AnalysisInsights = fixtures.Insights{}
	response := request("/de/reading")
	assert.Equal(t, http.StatusOK, response.Code)
	for _, forbidden := range []string{`id="language-view-panel"`, "Coverage across", "Language view", "Highest-impact unknown vocabulary", "Per-book spread"} {
		assert.NotContains(t, response.Body.String(), forbidden, "retired language view markup remains %q: %s", forbidden, response.Body.String())
	}
}

func TestLibraryHandlerServesTheCrossLanguageReading(t *testing.T) {
	t.Parallel()
	h, cookies, _, fixtureStore := readingFixtureSession(t)
	handler := requireHandler(t, h)
	store := &browseRecordingStore{Store: fixtureStore}
	handler.services.Store = storeDependencies(store)

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/reading?language=de&q=Dampf", nil)
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	assert.Equal(t, http.StatusOK, response.Code, "the cross-language page serves instead of redirecting")
	assert.Equal(t, "Dampf", store.query)
	assert.Empty(t, store.language, "the cross-language page reads every study language")
}

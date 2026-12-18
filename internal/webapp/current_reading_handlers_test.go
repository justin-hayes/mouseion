package webapp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderCurrentReadingSection(t *testing.T, currentReading *readingBookView, message, pageError, focusBookID string) string {
	t.Helper()
	var output bytes.Buffer
	require.NoError(t, CurrentReadingSection(currentReading, "csrf-token", message, pageError, focusBookID, false).Render(context.Background(), &output))
	return output.String()
}

func TestCurrentReadingSectionRendersEmptyStateAndLiveFeedback(t *testing.T) {
	t.Parallel()
	html := renderCurrentReadingSection(t, nil, "current reading cleared.", "", "")
	for _, want := range []string{
		`id="primary-goal-section"`,
		`id="goal-section-status"`,
		`role="status"`,
		"current reading cleared.",
		"No current Book yet",
		"Read a Book in Reading on your Device to make it the Current reading.",
	} {
		assert.Contains(t, html, want, "Goal section missing %q: %s", want, html)
	}

	html = renderCurrentReadingSection(t, nil, "", "This current reading changed since this page was loaded.", "")
	assert.True(t, strings.Contains(html, `role="alert"`) && strings.Contains(html, "This current reading changed since this page was loaded"), "Goal section did not render an accessible error: %s", html)
}

func TestCurrentReadingSectionRendersWithoutReadingOnlyOrReservedCopy(t *testing.T) {
	t.Parallel()
	currentReading := testReadingBook("goal", "Goal book", testAnalyzed)
	currentReadingHTML := renderCurrentReadingSection(t, &currentReading, "", "", "goal")
	assert.NotContains(t, currentReadingHTML, "Clear Current reading", "retired Goal clear action remained visible: %s", currentReadingHTML)
	assert.NotContains(t, currentReadingHTML, "Reading only", "the reading-only state needs a vocabulary snapshot, which no longer exists")
	assert.NotContains(t, currentReadingHTML, "Reserved vocabulary", "nothing is reserved while reading")
	assert.NotContains(t, currentReadingHTML, "set aside from vocabulary selection")
}

func TestIsCurrentReadingControlsCarryNoCommitmentAndStaySeparated(t *testing.T) {
	t.Parallel()
	currentReading := testReadingBook("goal", "Goal book", testAnalyzed)
	html := renderReading(t, readingPageView{CurrentReading: &currentReading})
	assert.NotContains(t, html, `action="/goal/books/`)
	assert.NotContains(t, html, `action="/reading/finish"`, "Finish is retired")
	assert.NotContains(t, html, `action="/reading/end"`, "End is retired")
	assert.NotContains(t, html, `expected_current_book_id`, "no lifecycle action carries a commitment token")
	assert.NotContains(t, html, `expected_current_snapshot_id`)
	currentReadingStart := strings.Index(html, `id="journey-book-goal"`)
	currentReadingEnd := strings.Index(html[currentReadingStart:], "</article>")
	currentReadingCard := html[currentReadingStart : currentReadingStart+currentReadingEnd]
	assert.NotContains(t, currentReadingCard, `action="/goal/books/`, "current Book card exposed a legacy Goal control: %s", currentReadingCard)
}

func TestMyBooksCurrentReadingControlsAndReadingLink(t *testing.T) {
	t.Parallel()
	books := []domain.MyBook{
		{Book: domain.Book{ID: "goal-book", OwnerID: "owner", Title: "Current goal"}, ReadingBucket: domain.ReadingBucketStarted, IsCurrentReading: true},
		{Book: domain.Book{ID: "other-book", OwnerID: "owner", Title: "Other book"}},
	}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", books, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))
	html := output.String()
	currentReadingStart := strings.Index(html, `aria-labelledby="book-title-goal-book"`)
	otherStart := strings.Index(html, `aria-labelledby="book-title-other-book"`)
	require.True(t, currentReadingStart >= 0 && otherStart >= 0, "book cards missing: %s", html)
	currentReadingCard := html[currentReadingStart:otherStart]
	otherCard := html[otherStart:]
	assert.Contains(t, currentReadingCard, "Started")
	assert.NotContains(t, currentReadingCard, "View in Reading", "Reading is not a page")
	assert.NotContains(t, currentReadingCard, "/reading#", "Reading is not a page")
	assert.NotContains(t, currentReadingCard, "To Read", "current Book was also presented as To Read: %s", currentReadingCard)
	assert.False(t, strings.Contains(otherCard, "Start reading") || strings.Contains(otherCard, `action="/goal/books/other-book"`), "Reading exposed a choose form: %s", otherCard)
}

func TestMyBooksPinsTheCurrentReadingAboveItsBooks(t *testing.T) {
	t.Parallel()
	current := testReadingBook("goal", "Goal book", testAnalyzed)
	current.Language = "de"
	current.Coverage = &domain.AnalysisCoverage{
		AnalyzableTokenCount: 1000, MatureTokenCount: 925, InStudyTokenCount: 950,
	}
	books := []domain.MyBook{{Book: domain.Book{ID: "other-book", OwnerID: "owner", Title: "Other book"}}}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", books, "", "", MyBooksBrowseState{CurrentReading: &current}).Render(context.Background(), &output))
	html := output.String()

	pinned, other := strings.Index(html, `id="primary-goal-section"`), strings.Index(html, `aria-labelledby="book-title-other-book"`)
	require.True(t, pinned >= 0 && other > pinned, "the Current reading is pinned above the Books: %s", html)
	for _, want := range []string{
		"data-comprehension-mature>92.5%</span>", "data-comprehension-in-study>2.5%</span>", "1,000 word occurrences",
	} {
		assert.Contains(t, html, want)
	}
	assert.NotContains(t, html, `action="/reading/finish"`, "Finish is retired")
	assert.NotContains(t, html, "Target coverage")
	assert.NotContains(t, html, "/reading/switch", "the Switch page is retired")
}

func readingFixtureSession(t *testing.T) (http.Handler, []*http.Cookie, string, *fixtures.Store) {
	t.Helper()
	return readingFixtureSessionWith(t, nil)
}

// readingFixtureSessionWith builds the fixture session and lets a test supply
// one service before the handler is constructed, such as a small catalog.
func readingFixtureSessionWith(t *testing.T, configure func(*Services)) (http.Handler, []*http.Cookie, string, *fixtures.Store) {
	t.Helper()
	return fixtureSessionWithStore(t, fixtures.NewStore(), configure)
}

// fixtureSessionWithStore builds the fixture session on one store and lets a
// test supply one service before the handler is constructed.
func fixtureSessionWithStore(t *testing.T, store *fixtures.Store, configure func(*Services)) (http.Handler, []*http.Cookie, string, *fixtures.Store) {
	t.Helper()
	authService := auth.New(fixtures.NewAuthStore(), time.Hour, time.Now)
	services := Services{Clock: time.Now, Auth: authService, Store: storeDependencies(store), Analysis: fixtures.Analysis{Store: store}, SessionLifetime: time.Hour}
	if configure != nil {
		configure(&services)
	}
	if services.WebAuth == nil {
		services.WebAuth = webauth.New(authService, services.PublicAddress, time.Hour)
	}
	h := New(services)
	csrfName := services.PublicAddress.CookieName(csrfCookie)
	loginPage := httptest.NewRecorder()
	h.ServeHTTP(loginPage, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/login", nil))
	initialCSRFCookie := findCSRFCookie(t, loginPage.Result().Cookies(), csrfName)
	token := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`).FindStringSubmatch(loginPage.Body.String())[1]
	loginRequest := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/login", strings.NewReader(url.Values{"csrf_token": {token}, "username": {fixtures.Username}, "password": {fixtures.Password}}.Encode()))
	loginRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginRequest.AddCookie(initialCSRFCookie)
	loginResponse := httptest.NewRecorder()
	h.ServeHTTP(loginResponse, loginRequest)
	require.Equal(t, http.StatusSeeOther, loginResponse.Code)
	cookies := loginResponse.Result().Cookies()
	return h, cookies, findCSRFCookie(t, cookies, csrfName).Value, store
}

func findCSRFCookie(t *testing.T, cookies []*http.Cookie, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range cookies {
		if cookie.Name == name {
			return cookie
		}
	}
	require.FailNowf(t, "cookie not found", "cookie %q not found", name)
	return nil
}

func readingTestRequest(t *testing.T, h http.Handler, path string, form url.Values, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	return response
}

func TestReadingPageShowsTheSameCurrentReadingWhateverTheActiveLanguage(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSession(t)
	ctx := context.Background()

	read := func() string {
		t.Helper()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/reading", nil)
		for _, cookie := range cookies {
			request.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		h.ServeHTTP(response, request)
		require.Equal(t, http.StatusOK, response.Code)
		return response.Body.String()
	}

	require.NoError(t, store.SetActiveStudyLanguage(ctx, fixtures.OwnerID, "it"))
	body := read()
	assert.Contains(t, body, `id="journey-book-`+fixtures.BookID+`"`, "the one Current reading does not follow the Last study language")
	assert.Contains(t, body, "Una meta italiana", "the Italian Books are still in Reading")
	assert.NotContains(t, body, "Reading Journey")
	assert.NotContains(t, body, "Primary Goal")

	require.NoError(t, store.SetActiveStudyLanguage(ctx, fixtures.OwnerID, "de"))
	again := read()
	assert.Contains(t, again, `id="journey-book-`+fixtures.BookID+`"`, "the Current reading is the same in every language")
	assert.NotContains(t, again, "set aside from vocabulary selection", "a reading reserves nothing")
}

func TestReadingPageShowsAStandInCurrentReading(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.AnalysisInsights = fixtures.Insights{}
	})
	// With the fixture's qualifying readings gone, the Greek stand-in is the one
	// Current reading across languages.
	store.DeleteBooks(fixtures.BookID, fixtures.ItalianGoalBookID)
	store.SeedReadingStandIn(fixtures.OwnerID)

	page := performReadingRequest(t, h, http.MethodGet, "/reading", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, `id="journey-book-`+fixtures.StandInBookID+`"`, "the stand-in is the hero: %s", body)
	for _, want := range []string{
		"Currently reading",
		"Ένα ξεκινημένο βιβλίο",
		"January 2, 2026",
		"How much of this book you can read",
		"data-comprehension-mature",
		`class="book-cover-media__image"`,
		"Book details",
		"Reading position",
	} {
		assert.Contains(t, body, want, "stand-in hero missing %q: %s", want, body)
	}
	assert.NotContains(t, body, "data-boost-book", "the hero offers no Boost action")
}

func TestMyBooksPageKeepsTheEmptyCurrentReadingOutOfTheOnboardingChecklist(t *testing.T) {
	t.Parallel()
	books := []domain.MyBook{{Book: domain.Book{ID: "to-read", OwnerID: "owner", Title: "To read"}}}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", books, "", "", MyBooksBrowseState{
		Enabled: true, LanguageLabel: "Deutsch", AllCount: 1, ScopeTotal: 1,
		Onboarding: &onboardingView{Username: "learner", HasBook: true},
	}).Render(context.Background(), &output))
	html := output.String()
	assert.Contains(t, html, `id="onboarding-title"`, "the checklist is shown: %s", html)
	assert.NotContains(t, html, "No current Book yet", "the checklist takes the empty state's place")
}

func TestReadingPageShowsAReportedCurrentReading(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.AnalysisInsights = fixtures.Insights{}
	})
	// With no qualifying or stand-in reading left, the reported Greek Book is
	// the one Current reading across languages.
	store.DeleteBooks(fixtures.BookID, fixtures.ItalianGoalBookID, "fixture-route-match")
	store.SeedReadingReported(fixtures.OwnerID)

	page := performReadingRequest(t, h, http.MethodGet, "/reading", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, `id="journey-book-`+fixtures.ReportedBookID+`"`, "the reported Book is the hero: %s", body)
	for _, want := range []string{
		"Currently reading",
		"Ένα δηλωμένο βιβλίο",
		"January 5, 2026",
		"How much of this book you can read",
		"data-comprehension-mature",
		`class="book-cover-media__image"`,
		"Book details",
		"Reading position",
	} {
		assert.Contains(t, body, want, "reported hero missing %q: %s", want, body)
	}
	assert.NotContains(t, body, "data-boost-book", "the hero offers no Boost action")
}

func TestReadingPageShowsTheEmptyStateOnlyWithoutAStartedBook(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSession(t)
	ctx := context.Background()
	books, err := store.ListMyBooksWithEvidence(ctx, fixtures.OwnerID)
	require.NoError(t, err)
	var started []string
	for _, book := range books {
		if book.WorkflowBucket() == domain.MyBookBucketStarted {
			started = append(started, book.Book.ID)
		}
	}
	require.NotEmpty(t, started, "the fixture has a Started Book")
	store.DeleteBooks(started...)

	page := performReadingRequest(t, h, http.MethodGet, "/reading", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "No current Book yet", "Books but no Started Book shows the empty Current reading state: %s", body)
	assert.Contains(t, body, "Read a Book in Reading on your Device to make it the Current reading.")
	assert.NotContains(t, body, "five minutes")
	assert.NotContains(t, body, `class="current-hero"`)
}

func TestReadingPageReservesNothingAndOffersNoDeck(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)

	page := performReadingRequest(t, h, http.MethodGet, "/reading", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.NotContains(t, body, "set aside from vocabulary selection")
	assert.NotContains(t, body, "Reserved vocabulary")
	assert.NotContains(t, body, "Prepare deck")
	assert.NotContains(t, body, "/deck/")
	assert.NotContains(t, body, "deck-preparations")
}

func TestReadingPageShowsEmptyActiveLanguageReading(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSession(t)
	ctx := context.Background()
	books, err := store.ListMyBooksWithEvidence(ctx, fixtures.OwnerID)
	require.NoError(t, err)
	for _, book := range books {
		if book.Book.LanguageTag == "it" && book.Book.ID != fixtures.ItalianGoalBookID && book.WorkflowBucket() == domain.MyBookBucketToRead {
			require.NoError(t, store.MarkBookPreviouslyRead(ctx, fixtures.OwnerID, book.Book.ID, time.Now()))
		}
	}
	require.NoError(t, store.SetActiveStudyLanguage(ctx, fixtures.OwnerID, "it"))

	// The working desk is gone: an address that names a Book moves to that Book's
	// detail page, which serves the word list.
	moved := performReadingRequest(t, h, http.MethodGet, "/reading?reading="+fixtures.BookID, nil, cookies)
	require.Equal(t, http.StatusSeeOther, moved.Code)
	require.Equal(t, bookDetailURL(fixtures.BookID), moved.Header().Get("Location"))
	response := performReadingRequest(t, h, http.MethodGet, moved.Header().Get("Location"), nil, cookies)
	assert.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `id="vocabulary-workflow"`, "the Book's words belong to its detail page")
	for _, retired := range []string{"Other To Read", "No other To Read books", "provisional-journey"} {
		assert.NotContains(t, body, retired)
	}
	assert.False(t, strings.Contains(body, `id="journey-book-fixture-empty"`) || strings.Contains(body, `id="journey-book-fixture-edge-content"`), "empty Italian Journey page exposed a member: %s", body)
}

func performReadingRequest(t *testing.T, h http.Handler, method, path string, form url.Values, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var body *strings.Reader
	if form == nil {
		body = strings.NewReader("")
	} else {
		body = strings.NewReader(form.Encode())
	}
	request := httptest.NewRequestWithContext(t.Context(), method, path, body)
	if form != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	return response
}

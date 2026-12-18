//go:build integration

package webapp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recordingAnalysis struct {
	fixtures.Analysis
	owner, source, scope string
	calls                int
}
type staticCapabilities struct {
	value analyzer.Capabilities
	err   error
}

func (s staticCapabilities) GetCapabilities(context.Context) (analyzer.Capabilities, error) {
	return s.value, s.err
}

func readyGerman() staticCapabilities {
	return staticCapabilities{value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{{Language: "de", DisplayName: "German", SupportedFeatures: []string{analyzer.FeatureDepparse}, Ready: true}}}}
}

func createAccount(t *testing.T, ctx context.Context, store *persistence.PostgresStore, username, password string) domain.User {
	t.Helper()
	hash := testutil.PasswordHash(password)
	u, err := store.CreateUserWithPassword(ctx, username, hash)
	require.NoError(t, err)
	return u
}

func (r *recordingAnalysis) SubmitReadingBookAnalysis(_ context.Context, owner, _, source string) (domain.AnalysisJobHandle, error) {
	r.owner, r.source, r.scope = owner, source, ""
	r.calls++
	return domain.AnalysisJobHandle{ID: 42, DisplayNumber: 1}, nil
}

func (r *recordingAnalysis) Get(_ context.Context, owner string, id int64) (domain.AnalysisJobStatus, error) {
	if owner != r.owner || id != 42 {
		return domain.AnalysisJobStatus{}, domain.ErrAnalysisJobNotFound
	}
	return domain.AnalysisJobStatus{ID: 42, DisplayNumber: 1, State: domain.AnalysisJobStateCompleted, Progress: 100, CorpusID: "corpus-result", Attempt: 1}, nil
}

func TestFirstAccountOnboardingAndExistingLogin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	authService := auth.New(store, time.Hour, time.Now)
	h := New(Services{Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: storeDependencies(store), Analysis: fixtures.Analysis{}, Capabilities: readyGerman(), SessionLifetime: time.Hour})

	page := perform(t, h, "GET", "/login", nil, nil)
	assert.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "Create your account", "body=%s", page.Body.String())
	assert.NotContains(t, page.Body.String(), `action="/login"`, "body=%s", page.Body.String())
	csrf := hiddenToken(t, page.Body.String())
	csrfCookieValue := cookieNamed(t, page.Result().Cookies(), csrfCookie)
	got := perform(t, h, "POST", "/onboarding", url.Values{"username": {"alice"}, "password": {"alice-password"}}, nil)
	assert.Equal(t, http.StatusForbidden, got.Code)
	created := perform(t, h, "POST", "/onboarding", url.Values{"csrf_token": {csrf}, "username": {"alice"}, "password": {"alice-password"}}, []*http.Cookie{csrfCookieValue})
	assert.Equal(t, http.StatusSeeOther, created.Code)
	assert.Equal(t, "/", created.Header().Get("Location"))
	assert.NotEmpty(t, cookieNamed(t, created.Result().Cookies(), webauth.CookieName).Value)

	page = perform(t, h, "GET", "/login", nil, nil)
	assert.Equal(t, http.StatusOK, page.Code)
	assert.NotContains(t, page.Body.String(), "Create your account", "body=%s", page.Body.String())
	assert.Contains(t, page.Body.String(), `action="/login"`, "body=%s", page.Body.String())
	navigationRequest := httptest.NewRequestWithContext(t.Context(), "GET", "/reading?sort=title", nil)
	navigationRequest.Header.Set("Accept", "text/html")
	navigationRequest.Header.Set("Sec-Fetch-Mode", "navigate")
	navigation := httptest.NewRecorder()
	h.ServeHTTP(navigation, navigationRequest)
	assert.Equal(t, http.StatusSeeOther, navigation.Code)
	assert.Equal(t, "/login?next=%2Freading%3Fsort%3Dtitle", navigation.Header().Get("Location"))
	returnPage := perform(t, h, "GET", navigation.Header().Get("Location"), nil, nil)
	assert.Contains(t, returnPage.Body.String(), `name="next" value="/reading?sort=title"`, "body=%s", returnPage.Body.String())
	returnCSRF := hiddenToken(t, returnPage.Body.String())
	returnCSRFCookie := cookieNamed(t, returnPage.Result().Cookies(), csrfCookie)
	returnedLogin := perform(t, h, "POST", "/login", url.Values{"csrf_token": {returnCSRF}, "next": {"/reading?sort=title"}, "username": {"alice"}, "password": {"alice-password"}}, []*http.Cookie{returnCSRFCookie})
	assert.Equal(t, http.StatusSeeOther, returnedLogin.Code)
	assert.Equal(t, "/reading?sort=title", returnedLogin.Header().Get("Location"))
	csrf = hiddenToken(t, page.Body.String())
	csrfCookieValue = cookieNamed(t, page.Result().Cookies(), csrfCookie)
	blocked := perform(t, h, "POST", "/onboarding", url.Values{"csrf_token": {csrf}, "username": {"bob"}, "password": {"bob-password"}}, []*http.Cookie{csrfCookieValue})
	assert.Equal(t, http.StatusNotFound, blocked.Code)
	login := perform(t, h, "POST", "/login", url.Values{"csrf_token": {csrf}, "username": {"alice"}, "password": {"alice-password"}}, []*http.Cookie{csrfCookieValue})
	assert.Equal(t, http.StatusSeeOther, login.Code)
	assert.Equal(t, "/", login.Header().Get("Location"))
}

func TestCookiesFollowPublicAddress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	authService := auth.New(store, time.Hour, time.Now)
	for _, tc := range []struct {
		name        string
		publicURL   string
		wantSession string
		wantCSRF    string
		wantTheme   string
		wantSecure  bool
	}{
		{name: "unset", publicURL: "", wantSession: "mouseion_session", wantCSRF: "mouseion_csrf", wantTheme: "mouseion_theme", wantSecure: false},
		{name: "plain HTTP", publicURL: "http://mouseion.example.ts.net", wantSession: "mouseion_session", wantCSRF: "mouseion_csrf", wantTheme: "mouseion_theme", wantSecure: false},
		{name: "HTTPS", publicURL: "https://mouseion.example.ts.net", wantSession: "__Host-mouseion_session", wantCSRF: "__Host-mouseion_csrf", wantTheme: "__Host-mouseion_theme", wantSecure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			publicAddress, err := webauth.ParsePublicAddress(tc.publicURL)
			require.NoError(t, err)
			username := "cookies-" + strings.ReplaceAll(strings.ToLower(tc.name), " ", "-")
			createAccount(t, ctx, store, username, "learner-password")
			h := New(Services{
				Clock: time.Now, Auth: authService,
				WebAuth:       webauth.New(authService, publicAddress, time.Hour),
				Store:         storeDependencies(store),
				Analysis:      fixtures.Analysis{},
				Capabilities:  readyGerman(),
				PublicAddress: publicAddress, SessionLifetime: time.Hour,
			})

			loginPage := perform(t, h, http.MethodGet, "/login", nil, nil)
			require.Equal(t, http.StatusOK, loginPage.Code)
			csrfCookieValue := cookieNamed(t, loginPage.Result().Cookies(), tc.wantCSRF)
			assertCookieAttributes(t, csrfCookieValue, tc.wantSecure)
			csrfToken := hiddenToken(t, loginPage.Body.String())

			login := perform(t, h, http.MethodPost, "/login", url.Values{"csrf_token": {csrfToken}, "username": {username}, "password": {"learner-password"}}, []*http.Cookie{csrfCookieValue})
			require.Equal(t, http.StatusSeeOther, login.Code, "sign-in body=%s", login.Body.String())
			loginCookies := login.Result().Cookies()
			sessionCookie := cookieNamed(t, loginCookies, tc.wantSession)
			rotatedCSRF := cookieNamed(t, loginCookies, tc.wantCSRF)
			assertCookieAttributes(t, sessionCookie, tc.wantSecure)
			assertCookieAttributes(t, rotatedCSRF, tc.wantSecure)

			signedIn := perform(t, h, http.MethodGet, "/reading", nil, []*http.Cookie{sessionCookie, rotatedCSRF})
			require.Equal(t, http.StatusOK, signedIn.Code, "signed-in page body=%s", signedIn.Body.String())

			appearance := perform(t, h, http.MethodPost, "/appearance", url.Values{"csrf_token": {rotatedCSRF.Value}, "theme": {"dark"}}, []*http.Cookie{sessionCookie, rotatedCSRF})
			require.Equal(t, http.StatusSeeOther, appearance.Code, "CSRF-protected POST body=%s", appearance.Body.String())
			assert.Equal(t, "/", appearance.Header().Get("Location"))
			theme := cookieNamed(t, appearance.Result().Cookies(), tc.wantTheme)
			assert.Equal(t, "dark", theme.Value)
			assertCookieAttributes(t, theme, tc.wantSecure)

			logout := perform(t, h, http.MethodPost, "/logout", url.Values{"csrf_token": {rotatedCSRF.Value}}, []*http.Cookie{sessionCookie, rotatedCSRF})
			require.Equal(t, http.StatusSeeOther, logout.Code, "sign-out body=%s", logout.Body.String())
			cleared := cookieNamed(t, logout.Result().Cookies(), tc.wantSession)
			assert.Empty(t, cleared.Value)
			assert.Negative(t, cleared.MaxAge)
			assertCookieAttributes(t, cleared, tc.wantSecure)
			clearedCSRF := cookieNamed(t, logout.Result().Cookies(), tc.wantCSRF)
			assert.Empty(t, clearedCSRF.Value)
			assert.Negative(t, clearedCSRF.MaxAge)
			assertCookieAttributes(t, clearedCSRF, tc.wantSecure)
			_, err = authService.Authenticate(ctx, sessionCookie.Value)
			require.Error(t, err, "form sign-out invalidated the active session")

			loginPage = perform(t, h, http.MethodGet, "/login", nil, nil)
			require.Equal(t, http.StatusOK, loginPage.Code)
			csrfCookieValue = cookieNamed(t, loginPage.Result().Cookies(), tc.wantCSRF)
			csrfToken = hiddenToken(t, loginPage.Body.String())
			login = perform(t, h, http.MethodPost, "/login", url.Values{"csrf_token": {csrfToken}, "username": {username}, "password": {"learner-password"}}, []*http.Cookie{csrfCookieValue})
			require.Equal(t, http.StatusSeeOther, login.Code, "second sign-in body=%s", login.Body.String())
			sessionCookie = cookieNamed(t, login.Result().Cookies(), tc.wantSession)

			jsonLogout := performWithHeader(t, h, http.MethodPost, "/logout", nil, []*http.Cookie{sessionCookie}, "Content-Type", "application/json")
			require.Equal(t, http.StatusNoContent, jsonLogout.Code, "JSON sign-out body=%s", jsonLogout.Body.String())
			jsonCleared := cookieNamed(t, jsonLogout.Result().Cookies(), tc.wantSession)
			assert.Empty(t, jsonCleared.Value)
			assert.Negative(t, jsonCleared.MaxAge)
			assertCookieAttributes(t, jsonCleared, tc.wantSecure)
			jsonClearedCSRF := cookieNamed(t, jsonLogout.Result().Cookies(), tc.wantCSRF)
			assert.Empty(t, jsonClearedCSRF.Value)
			assert.Negative(t, jsonClearedCSRF.MaxAge)
			assertCookieAttributes(t, jsonClearedCSRF, tc.wantSecure)
			_, err = authService.Authenticate(ctx, sessionCookie.Value)
			require.Error(t, err, "JSON sign-out invalidated the active session")
		})
	}
}

func assertCookieAttributes(t *testing.T, cookie *http.Cookie, wantSecure bool) {
	t.Helper()
	assert.True(t, cookie.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
	assert.Equal(t, "/", cookie.Path)
	assert.Equal(t, wantSecure, cookie.Secure)
	assert.Empty(t, cookie.Domain)
}

func TestAuthenticatedNeedsLanguageBookIsRetiredFromMyBooks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	owner := createAccount(t, ctx, store, "needs-language-owner", "owner-password")
	_, err = store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: "A tagged Book", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
	require.NoError(t, err)
	authService := auth.New(store, time.Hour, time.Now)
	h := New(Services{Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: storeDependencies(store), Analysis: fixtures.Analysis{}, Capabilities: readyGerman(), SessionLifetime: time.Hour})
	cookies, _ := loginCookies(t, h, owner.Username, "owner-password")
	page := perform(t, h, http.MethodGet, "/reading?needs-language", nil, cookies)
	assert.Equal(t, http.StatusOK, page.Code, "the needs-language browse state is ignored")

	browse, err := store.ListMyBooksBrowse(ctx, owner.ID, "", "", "", false, 0, 20)
	require.NoError(t, err)
	require.Len(t, browse.Items, 1, "the Book's existence keeps it in Reading")
	assert.Equal(t, domain.MyBookBucketToRead, browse.Items[0].WorkflowBucket())
	studyLanguages, err := store.ListStudyLanguages(ctx, owner.ID)
	require.NoError(t, err)
	require.Len(t, studyLanguages, 1, "a tagged Book produces its study-language scope")
	assert.Equal(t, "de", studyLanguages[0].Language)
}

func loginCookies(t *testing.T, h http.Handler, username, password string) ([]*http.Cookie, string) {
	t.Helper()
	page := perform(t, h, "GET", "/login", nil, nil)
	token := hiddenToken(t, page.Body.String())
	csrfCookieValue := cookieNamed(t, page.Result().Cookies(), csrfCookie)
	response := perform(t, h, "POST", "/login", url.Values{"csrf_token": {token}, "username": {username}, "password": {password}}, []*http.Cookie{csrfCookieValue})
	assert.Equal(t, http.StatusSeeOther, response.Code, "login %s=%d %s", username, response.Code, response.Body.String())
	csrfCookieValue = cookieNamed(t, response.Result().Cookies(), csrfCookie)
	return []*http.Cookie{csrfCookieValue, cookieNamed(t, response.Result().Cookies(), webauth.CookieName)}, csrfCookieValue.Value
}

func perform(t *testing.T, h http.Handler, method, path string, form url.Values, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return performWithHeader(t, h, method, path, form, cookies, "", "")
}

func performWithHeader(t *testing.T, h http.Handler, method, path string, form url.Values, cookies []*http.Cookie, header, value string) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	r := httptest.NewRequestWithContext(t.Context(), method, path, body)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if header != "" {
		r.Header.Set(header, value)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if location, ok := prefixedMyBooksRedirect(path, w); ok && method == http.MethodGet {
		return performWithHeader(t, h, method, location, form, cookies, header, value)
	}
	return w
}

func hiddenToken(t *testing.T, body string) string {
	t.Helper()
	match := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`).FindStringSubmatch(body)
	require.Len(t, match, 2, "csrf token absent: %s", body)
	return match[1]
}

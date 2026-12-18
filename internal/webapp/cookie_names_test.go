package webapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newHTTPSFixtureHandler(t *testing.T) http.Handler {
	t.Helper()
	address := mustParsePublicAddress(t, "https://mouseion.example.ts.net")
	store := fixtures.NewStore()
	authService := auth.New(fixtures.NewAuthStore(), time.Hour, time.Now)
	return New(Services{
		Clock: time.Now, Auth: authService,
		WebAuth:         webauth.New(authService, address, time.Hour),
		Store:           storeDependencies(store),
		Analysis:        fixtures.Analysis{Store: store},
		PublicAddress:   address,
		SessionLifetime: time.Hour,
	})
}

func signInHTTPSFixture(t *testing.T, h http.Handler) (*http.Cookie, *http.Cookie) {
	t.Helper()
	loginPage := httptest.NewRecorder()
	h.ServeHTTP(loginPage, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/login", nil))
	require.Equal(t, http.StatusOK, loginPage.Code)
	csrfCookieValue := cookieNamed(t, loginPage.Result().Cookies(), "__Host-mouseion_csrf")
	csrfToken := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`).FindStringSubmatch(loginPage.Body.String())[1]
	loginRequest := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/login", strings.NewReader(url.Values{"csrf_token": {csrfToken}, "username": {fixtures.Username}, "password": {fixtures.Password}}.Encode()))
	loginRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginRequest.AddCookie(csrfCookieValue)
	loginResponse := httptest.NewRecorder()
	h.ServeHTTP(loginResponse, loginRequest)
	require.Equal(t, http.StatusSeeOther, loginResponse.Code)
	cookies := loginResponse.Result().Cookies()
	return cookieNamed(t, cookies, "__Host-mouseion_session"), cookieNamed(t, cookies, "__Host-mouseion_csrf")
}

func TestPlainCookieNamesAreIgnoredUnderHTTPS(t *testing.T) {
	t.Parallel()
	h := newHTTPSFixtureHandler(t)
	activeSession, activeCSRF := signInHTTPSFixture(t, h)
	require.NotEmpty(t, activeSession.Value)
	require.NotEmpty(t, activeCSRF.Value)
	//nolint:gosec // a test request cookie; attributes matter only on responses.
	oldSession := &http.Cookie{Name: webauth.CookieName, Value: activeSession.Value}

	t.Run("old plain session cookie is treated as signed out for navigation", func(t *testing.T) {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/reading", nil)
		request.Header.Set("Accept", "text/html")
		request.Header.Set("Sec-Fetch-Mode", "navigate")
		request.AddCookie(oldSession)
		recorder := httptest.NewRecorder()
		h.ServeHTTP(recorder, request)
		require.Equal(t, http.StatusSeeOther, recorder.Code)
		require.Equal(t, "/login?next=%2Freading", recorder.Header().Get("Location"))
	})

	t.Run("old plain session cookie does not authorize an API request", func(t *testing.T) {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/library/books/fixture-book/previously-read", nil)
		request.Header.Set("Accept", "application/json")
		request.AddCookie(oldSession)
		recorder := httptest.NewRecorder()
		h.ServeHTTP(recorder, request)
		require.Equal(t, http.StatusUnauthorized, recorder.Code)
	})

	t.Run("old plain theme cookie follows the system theme", func(t *testing.T) {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/reading", nil)
		request.AddCookie(activeSession)
		//nolint:gosec // a test request cookie; attributes matter only on responses.
		request.AddCookie(&http.Cookie{Name: themeCookie, Value: "dark"})
		recorder := httptest.NewRecorder()
		h.ServeHTTP(recorder, request)
		require.Equal(t, http.StatusOK, recorder.Code)
		assert.NotContains(t, recorder.Body.String(), "data-theme")
		assert.Contains(t, recorder.Body.String(), `value="system" aria-pressed="true"`)
	})

	t.Run("old plain CSRF cookie does not authorize a mutation", func(t *testing.T) {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/appearance", strings.NewReader(url.Values{"csrf_token": {themeTestToken}, "theme": {"dark"}}.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.AddCookie(activeSession)
		//nolint:gosec // a test request cookie; attributes matter only on responses.
		request.AddCookie(&http.Cookie{Name: csrfCookie, Value: themeTestToken})
		recorder := httptest.NewRecorder()
		h.ServeHTTP(recorder, request)
		require.Equal(t, http.StatusForbidden, recorder.Code)
		assert.Empty(t, recorder.Result().Cookies())
	})
}

func TestLogoutAllClearsPrefixedCookiesUnderHTTPS(t *testing.T) {
	t.Parallel()
	assertCleared := func(t *testing.T, cookies []*http.Cookie) {
		t.Helper()
		for _, name := range []string{"__Host-mouseion_session", "__Host-mouseion_csrf"} {
			cookie := cookieNamed(t, cookies, name)
			assert.Empty(t, cookie.Value)
			assert.Negative(t, cookie.MaxAge)
			assert.True(t, cookie.Secure)
			assert.True(t, cookie.HttpOnly)
			assert.Equal(t, "/", cookie.Path)
			assert.Empty(t, cookie.Domain)
			assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
		}
	}

	t.Run("form", func(t *testing.T) {
		h := newHTTPSFixtureHandler(t)
		session, csrf := signInHTTPSFixture(t, h)
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/logout-all", strings.NewReader(url.Values{"csrf_token": {csrf.Value}}.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.AddCookie(session)
		request.AddCookie(csrf)
		recorder := httptest.NewRecorder()
		h.ServeHTTP(recorder, request)
		require.Equal(t, http.StatusSeeOther, recorder.Code)
		require.Equal(t, "/login", recorder.Header().Get("Location"))
		assertCleared(t, recorder.Result().Cookies())
	})

	t.Run("JSON", func(t *testing.T) {
		h := newHTTPSFixtureHandler(t)
		session, _ := signInHTTPSFixture(t, h)
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/logout-all", nil)
		request.Header.Set("Content-Type", "application/json")
		request.AddCookie(session)
		recorder := httptest.NewRecorder()
		h.ServeHTTP(recorder, request)
		require.Equal(t, http.StatusNoContent, recorder.Code)
		assertCleared(t, recorder.Result().Cookies())
	})
}

func cookieNamed(t *testing.T, cookies []*http.Cookie, name string) *http.Cookie {
	t.Helper()
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	require.FailNowf(t, "cookie absent", "cookie %q absent", name)
	return nil
}

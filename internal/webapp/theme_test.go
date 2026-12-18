package webapp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const themeTestToken = "0123456789abcdef0123456789abcdef"

func postAppearance(t *testing.T, h *Handler, form url.Values, referer string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://mouseion.test/appearance", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if referer != "" {
		request.Header.Set("Referer", referer)
	}
	//nolint:gosec // a test request cookie; attributes matter only on responses.
	request.AddCookie(&http.Cookie{Name: csrfCookie, Value: themeTestToken})
	recorder := httptest.NewRecorder()
	h.setAppearance(recorder, request)
	return recorder
}

func themeCookieOf(t *testing.T, recorder *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range recorder.Result().Cookies() {
		if c.Name == themeCookie {
			return c
		}
	}
	return nil
}

func TestSetAppearanceStoresChoiceAndRedirectsLocally(t *testing.T) {
	t.Parallel()
	h := &Handler{services: Services{PublicAddress: mustParsePublicAddress(t, "https://mouseion.test")}}
	recorder := postAppearance(t, h, url.Values{"csrf_token": {themeTestToken}, "theme": {"dark"}}, "http://mouseion.test/study?x=1")
	assert.Equal(t, http.StatusSeeOther, recorder.Code)
	assert.Equal(t, "/study?x=1", recorder.Header().Get("Location"))
	cookie := themeCookieOf(t, recorder)
	require.NotNil(t, cookie)
	assert.Equal(t, "dark", cookie.Value)
	assert.Equal(t, "/", cookie.Path)
	assert.Equal(t, 365*24*60*60, cookie.MaxAge)
	assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
	assert.True(t, cookie.HttpOnly)
	assert.True(t, cookie.Secure)
}

func TestSetAppearanceSecureOnlyWhenConfigured(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		publicURL  string
		wantSecure bool
	}{
		{name: "unset", publicURL: "", wantSecure: false},
		{name: "plain HTTP", publicURL: "http://mouseion.test", wantSecure: false},
		{name: "HTTPS", publicURL: "https://mouseion.test", wantSecure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &Handler{services: Services{PublicAddress: mustParsePublicAddress(t, tc.publicURL)}}
			recorder := postAppearance(t, h, url.Values{"csrf_token": {themeTestToken}, "theme": {"light"}}, "")
			cookie := themeCookieOf(t, recorder)
			require.NotNil(t, cookie)
			assert.Equal(t, tc.wantSecure, cookie.Secure)
			assert.Equal(t, "/", cookie.Path)
			assert.Equal(t, 365*24*60*60, cookie.MaxAge)
			assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
			assert.True(t, cookie.HttpOnly)
			assert.Equal(t, "/", recorder.Header().Get("Location"))
		})
	}
}

func TestSetAppearanceSystemDeletesCookie(t *testing.T) {
	t.Parallel()
	recorder := postAppearance(t, &Handler{}, url.Values{"csrf_token": {themeTestToken}, "theme": {"system"}}, "")
	assert.Equal(t, http.StatusSeeOther, recorder.Code)
	cookie := themeCookieOf(t, recorder)
	require.NotNil(t, cookie)
	assert.Empty(t, cookie.Value)
	assert.Negative(t, cookie.MaxAge)
}

func TestSetAppearanceRejectsUnknownThemeAndBadCSRF(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		form url.Values
		code int
	}{
		"unknown theme": {url.Values{"csrf_token": {themeTestToken}, "theme": {"sepia"}}, http.StatusBadRequest},
		"wrong token":   {url.Values{"csrf_token": {"wrong"}, "theme": {"dark"}}, http.StatusForbidden},
		"missing token": {url.Values{"theme": {"dark"}}, http.StatusForbidden},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			recorder := postAppearance(t, &Handler{}, tc.form, "")
			require.Equal(t, tc.code, recorder.Code)
			assert.Nil(t, themeCookieOf(t, recorder))
		})
	}
}

func TestSetAppearanceFallsBackForForeignOrMissingReferer(t *testing.T) {
	t.Parallel()
	for _, referer := range []string{"https://evil.example/x", "http://evil.example/study", "//evil.example/x", "evil", "http://mouseion.test//evil.example", "%zz", ""} {
		recorder := postAppearance(t, &Handler{}, url.Values{"csrf_token": {themeTestToken}, "theme": {"dark"}}, referer)
		assert.Equal(t, "/", recorder.Header().Get("Location"), referer)
	}
}

func TestLayoutRendersThemeFromCookie(t *testing.T) {
	t.Parallel()
	render := func(cookie string, user *domain.User) string {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/reading?a=b", nil)
		if cookie != "" {
			//nolint:gosec // a test request cookie; attributes matter only on responses.
			request.AddCookie(&http.Cookie{Name: themeCookie, Value: cookie})
		}
		var out bytes.Buffer
		require.NoError(t, ShellLayout("T", user, "csrf", NavigationReading).Render(withTheme(request).Context(), &out))
		return out.String()
	}
	signedIn := &domain.User{Username: "justin"}
	for _, theme := range []string{"light", "dark"} {
		page := render(theme, signedIn)
		assert.Contains(t, page, `<html lang="en" data-theme="`+theme+`">`)
		assert.Equal(t, 1, strings.Count(page, `aria-pressed="true"`))
		assert.Contains(t, page, `value="`+theme+`" aria-pressed="true"`)
		assert.NotContains(t, page, "a=b", "the page never echoes its own URL")
	}
	for _, cookie := range []string{"", "system", "bogus"} {
		page := render(cookie, signedIn)
		assert.NotContains(t, page, "data-theme")
		assert.Contains(t, page, `value="system" aria-pressed="true"`)
		assert.Equal(t, 2, strings.Count(page, `aria-pressed="false"`))
	}
	assert.Contains(t, render("dark", nil), `<html lang="en" data-theme="dark">`)
	assert.Equal(t, themeSystem, themeFromContext(context.Background()))
}

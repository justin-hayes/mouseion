package webapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRotateCSRFFollowsPublicAddress(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		publicURL  string
		wantName   string
		wantSecure bool
	}{
		{name: "unset", publicURL: "", wantName: "mouseion_csrf", wantSecure: false},
		{name: "plain HTTP", publicURL: "http://mouseion.example.ts.net", wantName: "mouseion_csrf", wantSecure: false},
		{name: "HTTPS", publicURL: "https://mouseion.example.ts.net", wantName: "__Host-mouseion_csrf", wantSecure: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &Handler{services: Services{PublicAddress: mustParsePublicAddress(t, tt.publicURL), SessionLifetime: time.Hour}}
			recorder := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/login", nil)

			token := h.rotateCSRF(recorder, request)

			require.NotEmpty(t, token)
			cookies := recorder.Result().Cookies()
			require.Len(t, cookies, 1)
			cookie := cookies[0]
			assert.Equal(t, tt.wantName, cookie.Name)
			assert.Equal(t, token, cookie.Value)
			assert.Equal(t, tt.wantSecure, cookie.Secure)
			assert.True(t, cookie.HttpOnly)
			assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
			assert.Equal(t, "/", cookie.Path)
			assert.Empty(t, cookie.Domain)
			assert.Equal(t, int(time.Hour.Seconds()), cookie.MaxAge)
		})
	}
}

func TestCSRFIgnoresPlainCookieUnderHTTPS(t *testing.T) {
	t.Parallel()
	h := &Handler{services: Services{PublicAddress: mustParsePublicAddress(t, "https://mouseion.example.ts.net"), SessionLifetime: time.Hour}}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/login", nil)
	oldToken := "0123456789abcdef0123456789abcdef"
	//nolint:gosec // a test request cookie; attributes matter only on responses.
	request.AddCookie(&http.Cookie{Name: csrfCookie, Value: oldToken})
	recorder := httptest.NewRecorder()

	token := h.csrf(recorder, request)

	require.NotEqual(t, oldToken, token)
	cookies := recorder.Result().Cookies()
	require.Len(t, cookies, 1)
	require.Equal(t, "__Host-"+csrfCookie, cookies[0].Name)
	require.Equal(t, token, cookies[0].Value)
	require.True(t, cookies[0].Secure)
}

func TestCheckCSRFReadsOnlyTheActiveCookieUnderHTTPS(t *testing.T) {
	t.Parallel()
	h := &Handler{services: Services{PublicAddress: mustParsePublicAddress(t, "https://mouseion.example.ts.net")}}
	token := "0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		name       string
		cookieName string
		want       bool
	}{
		{name: "old plain cookie is rejected", cookieName: csrfCookie, want: false},
		{name: "prefixed cookie is accepted", cookieName: "__Host-" + csrfCookie, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			form := url.Values{"csrf_token": {token}}
			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/appearance", strings.NewReader(form.Encode()))
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			//nolint:gosec // a test request cookie; attributes matter only on responses.
			request.AddCookie(&http.Cookie{Name: tc.cookieName, Value: token})
			recorder := httptest.NewRecorder()
			assert.Equal(t, tc.want, h.checkCSRF(recorder, request))
			if !tc.want {
				assert.Equal(t, http.StatusForbidden, recorder.Code)
			}
		})
	}
}

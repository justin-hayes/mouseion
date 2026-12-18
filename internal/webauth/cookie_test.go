package webauth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPublicAddressCookieNameUsesHostPrefixOnlyUnderHTTPS(t *testing.T) {
	tests := []struct {
		name      string
		publicURL string
		want      string
	}{
		{"unset", "", "mouseion_session"},
		{"plain HTTP", "http://mouseion.example.ts.net", "mouseion_session"},
		{"HTTPS", "https://mouseion.example.ts.net", "__Host-mouseion_session"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			address, err := ParsePublicAddress(tt.publicURL)
			require.NoError(t, err)
			require.Equal(t, tt.want, address.CookieName(CookieName))
		})
	}
}

func TestNewCookieAppliesSharedAttributesFollowingPublicAddress(t *testing.T) {
	tests := []struct {
		name       string
		publicURL  string
		wantHeader string
	}{
		{"unset", "", "mouseion_session=token-value; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax"},
		{"plain HTTP", "http://mouseion.example.ts.net", "mouseion_session=token-value; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax"},
		{"HTTPS", "https://mouseion.example.ts.net", "__Host-mouseion_session=token-value; Path=/; Max-Age=3600; HttpOnly; Secure; SameSite=Lax"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			address, err := ParsePublicAddress(tt.publicURL)
			require.NoError(t, err)
			w := httptest.NewRecorder()
			http.SetCookie(w, NewCookie(address.CookieName(CookieName), "token-value", address, 3600))
			require.Equal(t, tt.wantHeader, w.Header().Get("Set-Cookie"))
		})
	}
}

func TestSetCookieFollowsPublicAddress(t *testing.T) {
	tests := []struct {
		name       string
		publicURL  string
		wantHeader string
	}{
		{"unset", "", "mouseion_session=token-value; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax"},
		{"plain HTTP", "http://mouseion.example.ts.net", "mouseion_session=token-value; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax"},
		{"HTTPS", "https://mouseion.example.ts.net", "__Host-mouseion_session=token-value; Path=/; Max-Age=3600; HttpOnly; Secure; SameSite=Lax"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			address, err := ParsePublicAddress(tt.publicURL)
			require.NoError(t, err)
			w := httptest.NewRecorder()
			(&Handler{publicAddress: address, lifetime: time.Hour}).setCookie(w, "token-value")
			require.Equal(t, tt.wantHeader, w.Header().Get("Set-Cookie"))
		})
	}
}

func TestClearCookieExpiresSessionFollowingPublicAddress(t *testing.T) {
	tests := []struct {
		name       string
		publicURL  string
		wantHeader string
	}{
		{"unset", "", "mouseion_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax"},
		{"plain HTTP", "http://mouseion.example.ts.net", "mouseion_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax"},
		{"HTTPS", "https://mouseion.example.ts.net", "__Host-mouseion_session=; Path=/; Max-Age=0; HttpOnly; Secure; SameSite=Lax"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			address, err := ParsePublicAddress(tt.publicURL)
			require.NoError(t, err)
			w := httptest.NewRecorder()
			(&Handler{publicAddress: address}).clearCookie(w)
			require.Equal(t, tt.wantHeader, w.Header().Get("Set-Cookie"))
		})
	}
}

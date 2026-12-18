package webapp

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/require"
)

func mustParsePublicAddress(t *testing.T, raw string) webauth.PublicAddress {
	t.Helper()
	address, err := webauth.ParsePublicAddress(raw)
	require.NoError(t, err)
	return address
}

func TestSetSessionFollowsPublicAddress(t *testing.T) {
	t.Parallel()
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
			h := &Handler{services: Services{PublicAddress: mustParsePublicAddress(t, tt.publicURL), SessionLifetime: time.Hour}}
			w := httptest.NewRecorder()
			h.setSession(w, "token-value")
			require.Equal(t, tt.wantHeader, w.Header().Get("Set-Cookie"))
		})
	}
}

func TestClearSessionExpiresCookieFollowingPublicAddress(t *testing.T) {
	t.Parallel()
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
			h := &Handler{services: Services{PublicAddress: mustParsePublicAddress(t, tt.publicURL)}}
			w := httptest.NewRecorder()
			h.clearSession(w)
			require.Equal(t, tt.wantHeader, w.Header().Get("Set-Cookie"))
		})
	}
}

package webapp

import (
	"net/http"
	"net/http/httptest"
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
		wantSecure bool
	}{
		{name: "unset", publicURL: "", wantSecure: false},
		{name: "plain HTTP", publicURL: "http://mouseion.example.ts.net", wantSecure: false},
		{name: "HTTPS", publicURL: "https://mouseion.example.ts.net", wantSecure: true},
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
			assert.Equal(t, csrfCookie, cookie.Name)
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

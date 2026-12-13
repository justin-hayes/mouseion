package webauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func koreaderGet(h http.Handler, user, key string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, KoreaderPrefix+"/plugin", nil)
	r.Header.Set("X-Auth-User", user)
	r.Header.Set("X-Auth-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestKoreaderPluginAnswersTheExpectedVersion(t *testing.T) {
	w := koreaderGet(NewKoreader(fakeDevices{}, &fakeLookups{}, &fakePageVisits{}, &fakeHighlights{}, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now), "palma-k3f9", "good")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"expected_version":"`+KoreaderPluginVersion+`"}`, w.Body.String())
}

func TestKoreaderPluginRefusesWithoutAValidCredential(t *testing.T) {
	h := NewKoreader(fakeDevices{}, &fakeLookups{}, &fakePageVisits{}, &fakeHighlights{}, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now)

	for name, w := range map[string]*httptest.ResponseRecorder{
		"wrong key":  koreaderGet(h, "palma-k3f9", "bad"),
		"no headers": koreaderGet(h, "", ""),
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, http.StatusUnauthorized, w.Code)
			require.JSONEq(t, `{"code":2001,"message":"Unauthorized"}`, w.Body.String())
		})
	}
}

func TestKoreaderPluginNeedsNeitherSessionNorCSRF(t *testing.T) {
	// A credential alone is enough: the request carries no cookie and no token.
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, KoreaderPrefix+"/plugin", nil)
	r.Header.Set("X-Auth-User", "palma-k3f9")
	r.Header.Set("X-Auth-Key", "good")
	w := httptest.NewRecorder()

	NewKoreader(fakeDevices{}, &fakeLookups{}, &fakePageVisits{}, &fakeHighlights{}, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now).ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
}

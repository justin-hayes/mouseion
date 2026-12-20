package webauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeCalibre struct{ err error }

func (f fakeCalibre) AuthenticateCalibreLibrary(_ context.Context, username, key string) (auth.CalibreIdentity, error) {
	if f.err != nil {
		return auth.CalibreIdentity{}, f.err
	}
	if username != "shelf-k3f9" || key != "good" {
		return auth.CalibreIdentity{}, auth.ErrInvalidCalibreCredential
	}
	return auth.CalibreIdentity{OwnerID: "owner"}, nil
}

func calibreGet(h http.Handler, user, key string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/calibre/v1/version", nil)
	r.Header.Set("X-Auth-User", user)
	r.Header.Set("X-Auth-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestCalibreVersionAnswersTheExpectedPluginVersion(t *testing.T) {
	w := calibreGet(NewCalibre(fakeCalibre{}, nil, nil), "shelf-k3f9", "good")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"plugin_version":"`+CalibrePluginVersion+`"}`, w.Body.String())
	assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
}

func TestCalibreRefusalsAreAlikeJSON401(t *testing.T) {
	h := NewCalibre(fakeCalibre{}, nil, nil)
	for name, tc := range map[string]struct{ user, key string }{"wrong key": {"shelf-k3f9", "bad"}, "unknown": {"nobody", "good"}, "none": {"", ""}} {
		w := calibreGet(h, tc.user, tc.key)
		require.Equal(t, http.StatusUnauthorized, w.Code, name)
		assert.JSONEq(t, `{"error":"unauthorized"}`, w.Body.String(), name)
		assert.Equal(t, "application/json", w.Header().Get("Content-Type"), name)
	}
}

func TestCalibreStoreFailureIsNot401(t *testing.T) {
	w := calibreGet(NewCalibre(fakeCalibre{err: errors.New("db down")}, nil, nil), "u", "k")
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.JSONEq(t, `{"error":"server error"}`, w.Body.String())
}

func TestRequireCalibreExposesIdentityAndIgnoresTheSessionCookie(t *testing.T) {
	var got auth.CalibreIdentity
	h := RequireCalibre(fakeCalibre{}, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, _ = CalibreFromContext(r.Context())
	}))
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
	r.AddCookie(NewCookie(CookieName, "anything", PublicAddress{}, 60))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	assert.Equal(t, http.StatusUnauthorized, w.Code, "a session cookie authenticates nothing here")
	assert.Empty(t, w.Result().Cookies())

	r = httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
	r.Header.Set("X-Auth-User", "shelf-k3f9")
	r.Header.Set("X-Auth-Key", "good")
	h.ServeHTTP(httptest.NewRecorder(), r)
	assert.Equal(t, "owner", got.OwnerID)
	_, ok := CalibreFromContext(context.Background())
	assert.False(t, ok)
}

func calibrePostTo(h http.Handler, path, user, key string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/calibre/v1"+path, nil)
	r.Header.Set("X-Auth-User", user)
	r.Header.Set("X-Auth-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func calibrePost(h http.Handler, user, key string) *httptest.ResponseRecorder {
	return calibrePostTo(h, "/books", user, key)
}

func TestCalibrePushIsBehindTheCalibreCredential(t *testing.T) {
	var reached int
	push := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, ok := CalibreFromContext(r.Context())
		assert.True(t, ok)
		assert.Equal(t, "owner", identity.OwnerID)
		reached++
		w.WriteHeader(http.StatusNoContent)
	})
	h := NewCalibre(fakeCalibre{}, push, nil)

	refused := calibrePost(h, "shelf-k3f9", "bad")
	assert.Equal(t, http.StatusUnauthorized, refused.Code)
	assert.JSONEq(t, `{"error":"unauthorized"}`, refused.Body.String())
	assert.Zero(t, reached, "a refused credential never reaches the push handler")

	assert.Equal(t, http.StatusNoContent, calibrePost(h, "shelf-k3f9", "good").Code)
	assert.Equal(t, 1, reached)
}

func TestCalibreCheckIsBehindTheCalibreCredential(t *testing.T) {
	var reached int
	push := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("a check request reached the push handler")
	})
	check := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, ok := CalibreFromContext(r.Context())
		assert.True(t, ok)
		assert.Equal(t, "owner", identity.OwnerID)
		reached++
		w.WriteHeader(http.StatusNoContent)
	})
	h := NewCalibre(fakeCalibre{}, push, check)

	refused := calibrePostTo(h, "/books/check", "shelf-k3f9", "bad")
	assert.Equal(t, http.StatusUnauthorized, refused.Code)
	assert.JSONEq(t, `{"error":"unauthorized"}`, refused.Body.String())
	assert.Zero(t, reached, "a refused credential never reaches the check handler")

	assert.Equal(t, http.StatusNoContent, calibrePostTo(h, "/books/check", "shelf-k3f9", "good").Code)
	assert.Equal(t, 1, reached)
}

func TestCalibreWithoutPushLeavesBooksUnmounted(t *testing.T) {
	h := NewCalibre(fakeCalibre{}, nil, nil)
	assert.Equal(t, http.StatusNotFound, calibrePost(h, "shelf-k3f9", "good").Code)
	assert.Equal(t, http.StatusNotFound, calibrePostTo(h, "/books/check", "shelf-k3f9", "good").Code)
}

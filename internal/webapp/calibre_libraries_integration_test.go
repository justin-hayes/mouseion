//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const calibreUnauthorized = `{"error":"unauthorized"}`

// calibreVersionRequest sends what the plugin sends: the X-Auth-User and X-Auth-Key
// headers (omitted when empty).
func calibreVersionRequest(t *testing.T, h http.Handler, user, key string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/calibre/v1/version", nil)
	if user != "" {
		r.Header.Set("X-Auth-User", user)
		r.Header.Set("X-Auth-Key", key)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestCalibreLibraryCredentialAgainstPostgres(t *testing.T) {
	t.Setenv("MOUSEION_SECRET", "calibre-integration-secret-0123456789")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	authService := auth.New(store, time.Hour)
	devices := auth.NewDeviceService(store)
	libraries := auth.NewCalibreService(store)
	alice := createAccount(t, ctx, store, "calibre-alice", "alice-password")
	createAccount(t, ctx, store, "calibre-bob", "bob-password")
	deps := storeDependencies(store)
	deps.Devices = devices
	deps.CalibreLibraries = libraries
	web := New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: deps, CatalogueSync: fixtures.NewCatalogueSync(fixtures.NewStore()), SessionLifetime: time.Hour})
	// The outer mux of cmd/server: both device surfaces beside the session-authenticated web app.
	h := http.NewServeMux()
	h.Handle(webauth.KosyncPrefix+"/", webauth.NewKosync(devices))
	h.Handle(webauth.CalibrePrefix+"/", webauth.NewCalibre(libraries))
	h.Handle("/", web)

	aliceCookies, aliceCSRF := loginCookies(t, h, alice.Username, "alice-password")
	bobCookies, bobCSRF := loginCookies(t, h, "calibre-bob", "bob-password")

	added := perform(t, h, http.MethodPost, "/devices/calibre-libraries", url.Values{"csrf_token": {aliceCSRF}, "name": {"Latin Shelf"}}, aliceCookies)
	require.Equal(t, http.StatusOK, added.Code)
	username := regexp.MustCompile(`id="calibre-username">([^<]+)<`).FindStringSubmatch(added.Body.String())[1]
	password := regexp.MustCompile(`id="calibre-password">([^<]+)<`).FindStringSubmatch(added.Body.String())[1]
	key := auth.DeviceKey(password)

	t.Run("a good credential reads the expected plugin version", func(t *testing.T) {
		response := calibreVersionRequest(t, h, username, key)
		require.Equal(t, http.StatusOK, response.Code)
		assert.JSONEq(t, `{"plugin_version":"`+webauth.CalibrePluginVersion+`"}`, response.Body.String())
		assert.Equal(t, "application/json", response.Header().Get("Content-Type"))
		assert.Empty(t, response.Result().Cookies(), "a Calibre login issues no session cookie")
	})

	t.Run("every other credential is a JSON 401", func(t *testing.T) {
		deviceCredential, err := devices.IssueDevice(ctx, alice.ID, "Palma")
		require.NoError(t, err)
		tests := []struct{ name, username, key string }{
			{"wrong key", username, auth.DeviceKey("wrong")},
			{"unknown user", "nobody-abcd", key},
			{"no headers", "", ""},
			{"a Device credential", deviceCredential.Device.Username, auth.DeviceKey(deviceCredential.Password)},
			{"account password", alice.Username, auth.DeviceKey("alice-password")},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				response := calibreVersionRequest(t, h, tc.username, tc.key)
				require.Equal(t, http.StatusUnauthorized, response.Code)
				assert.JSONEq(t, calibreUnauthorized, response.Body.String())
				assert.Equal(t, "application/json", response.Header().Get("Content-Type"))
			})
		}
	})

	t.Run("a session cookie opens nothing under /calibre/v1", func(t *testing.T) {
		response := calibreVersionRequest(t, h, "", "", aliceCookies...)
		assert.Equal(t, http.StatusUnauthorized, response.Code)
		assert.JSONEq(t, calibreUnauthorized, response.Body.String())
	})

	t.Run("a Calibre credential is refused on every device route", func(t *testing.T) {
		response := kosyncRequest(t, h, http.MethodGet, "/kosync/users/auth", username, key, "")
		assert.Equal(t, http.StatusUnauthorized, response.Code)
		assert.JSONEq(t, kosyncUnauthorized, response.Body.String())
	})

	t.Run("Calibre credentials open no web page", func(t *testing.T) {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/devices", nil)
		r.Header.Set("X-Auth-User", username)
		r.Header.Set("X-Auth-Key", key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		assert.NotEqual(t, http.StatusOK, w.Code)
		assert.NotContains(t, w.Body.String(), username)
	})

	t.Run("a revoked Calibre library is refused like an unknown one", func(t *testing.T) {
		_, err := store.Pool().Exec(ctx, `UPDATE calibre_libraries SET revoked_at = now() WHERE username = $1`, username)
		require.NoError(t, err)
		response := calibreVersionRequest(t, h, username, key)
		assert.Equal(t, http.StatusUnauthorized, response.Code)
		assert.JSONEq(t, calibreUnauthorized, response.Body.String())
		assert.Contains(t, perform(t, h, http.MethodGet, "/devices", nil, aliceCookies).Body.String(), "Revoked")
		_, err = store.Pool().Exec(ctx, `UPDATE calibre_libraries SET revoked_at = NULL WHERE username = $1`, username)
		require.NoError(t, err)
	})

	t.Run("the Devices page lists the library without its password", func(t *testing.T) {
		body := perform(t, h, http.MethodGet, "/devices", nil, aliceCookies).Body.String()
		assert.Contains(t, body, "Latin Shelf")
		assert.Contains(t, body, username)
		assert.Contains(t, body, "Last push: Never")
		assert.NotContains(t, body, password)
	})

	t.Run("another owner never sees the library", func(t *testing.T) {
		page := perform(t, h, http.MethodGet, "/devices", nil, bobCookies)
		assert.NotContains(t, page.Body.String(), username)
		assert.Contains(t, page.Body.String(), "No Calibre libraries yet")
		bobAdded := perform(t, h, http.MethodPost, "/devices/calibre-libraries", url.Values{"csrf_token": {bobCSRF}, "name": {"Latin Shelf"}}, bobCookies)
		require.Equal(t, http.StatusOK, bobAdded.Code)
		again := perform(t, h, http.MethodGet, "/devices", nil, aliceCookies)
		assert.Equal(t, 1, strings.Count(again.Body.String(), "Last push: "))
	})
}

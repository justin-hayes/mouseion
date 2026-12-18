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
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	kosyncAccept       = "application/vnd.koreader.v1+json"
	kosyncUnauthorized = `{"code":2001,"message":"Unauthorized"}`
)

// kosyncRequest sends what KOReader sends: the vendor Accept header and the
// x-auth-user and x-auth-key headers (omitted when empty).
func kosyncRequest(t *testing.T, h http.Handler, method, path, user, key, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	r.Header.Set("Accept", kosyncAccept)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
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

func TestKosyncLoginWithDeviceCredentialAgainstPostgres(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	authService := auth.New(store, time.Hour, time.Now)
	devices := auth.NewDeviceService(store, time.Now)
	alice := createAccount(t, ctx, store, "kosync-alice", "alice-password")
	bob := createAccount(t, ctx, store, "kosync-bob", "bob-password")
	deps := storeDependencies(store)
	deps.Devices = devices
	deps.CalibreLibraries = auth.NewCalibreService(store, time.Now)
	web := New(Services{Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: deps, SessionLifetime: time.Hour})
	// The outer mux of cmd/server: /kosync/ beside the session-authenticated web app.
	h := http.NewServeMux()
	h.Handle(webauth.KosyncPrefix+"/", webauth.NewKosync(devices, store, time.Now))
	h.Handle(webauth.KoreaderPrefix+"/", webauth.NewKoreader(devices, store, store, store, store, store, time.Now))
	h.Handle("/", web)

	aliceCookies, aliceCSRF := loginCookies(t, h, alice.Username, "alice-password")
	added := perform(t, h, http.MethodPost, "/devices", url.Values{"csrf_token": {aliceCSRF}, "name": {"Palma"}}, aliceCookies)
	require.Equal(t, http.StatusOK, added.Code)
	username := regexp.MustCompile(`id="device-username">([^<]+)<`).FindStringSubmatch(added.Body.String())[1]
	password := regexp.MustCompile(`id="device-password">([^<]+)<`).FindStringSubmatch(added.Body.String())[1]
	key := auth.DeviceKey(password)

	t.Run("never seen before the first login", func(t *testing.T) {
		assert.Contains(t, perform(t, h, http.MethodGet, "/devices", nil, aliceCookies).Body.String(), `Last sync</dt><dd class="device-card__last">Never</dd>`)
	})

	t.Run("a good credential logs in", func(t *testing.T) {
		response := kosyncRequest(t, h, http.MethodGet, "/kosync/users/auth", username, key, "")
		assert.Equal(t, http.StatusOK, response.Code)
		assert.JSONEq(t, `{"authorized":"OK"}`, response.Body.String())
		assert.Equal(t, "application/json", response.Header().Get("Content-Type"))
		assert.Empty(t, response.Result().Cookies(), "a device login issues no session cookie")
	})

	t.Run("the Devices page shows when it was last seen", func(t *testing.T) {
		body := perform(t, h, http.MethodGet, "/devices", nil, aliceCookies).Body.String()
		assert.NotContains(t, body, `Last sync</dt><dd class="device-card__last">Never</dd>`)
		assert.Contains(t, body, `Last sync</dt><dd class="device-card__last">`)
	})

	t.Run("refusals are alike", func(t *testing.T) {
		tests := []struct{ name, username, key string }{
			{"wrong key", username, auth.DeviceKey("wrong")},
			{"upper-case key", username, strings.ToUpper(key)},
			{"unknown user", "nobody-abcd", key},
			{"no headers", "", ""},
			{"account password", alice.Username, auth.DeviceKey("alice-password")},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				response := kosyncRequest(t, h, http.MethodGet, "/kosync/users/auth", tc.username, tc.key, "")
				require.Equal(t, http.StatusUnauthorized, response.Code)
				assert.JSONEq(t, kosyncUnauthorized, response.Body.String())
				assert.Equal(t, "application/json", response.Header().Get("Content-Type"))
			})
		}
	})

	t.Run("the plugin version endpoint takes the same credential and no session", func(t *testing.T) {
		good := kosyncRequest(t, h, http.MethodGet, "/koreader/v1/plugin", username, key, "")
		assert.Equal(t, http.StatusOK, good.Code)
		assert.JSONEq(t, `{"expected_version":"`+webauth.KoreaderPluginVersion+`"}`, good.Body.String())
		assert.Empty(t, good.Result().Cookies())

		bad := kosyncRequest(t, h, http.MethodGet, "/koreader/v1/plugin", username, auth.DeviceKey("wrong"), "")
		assert.Equal(t, http.StatusUnauthorized, bad.Code)
		assert.JSONEq(t, kosyncUnauthorized, bad.Body.String())

		anonymous := kosyncRequest(t, h, http.MethodGet, "/koreader/v1/plugin", "", "", "")
		assert.Equal(t, http.StatusUnauthorized, anonymous.Code)
	})

	t.Run("a revoked Device is refused like an unknown one", func(t *testing.T) {
		_, err := store.Pool().Exec(ctx, `UPDATE devices SET revoked_at = now() WHERE username = $1`, username)
		require.NoError(t, err)
		response := kosyncRequest(t, h, http.MethodGet, "/kosync/users/auth", username, key, "")
		assert.Equal(t, http.StatusUnauthorized, response.Code)
		assert.JSONEq(t, kosyncUnauthorized, response.Body.String())
		_, err = store.Pool().Exec(ctx, `UPDATE devices SET revoked_at = NULL WHERE username = $1`, username)
		require.NoError(t, err)
	})

	t.Run("Register is always refused with 402", func(t *testing.T) {
		bodies := map[string]string{"valid JSON": `{"username":"new","password":"` + key + `"}`, "not JSON": `not json`, "empty": "", "oversized": strings.Repeat("x", (1<<20)+1)}
		for name, body := range bodies {
			t.Run(name, func(t *testing.T) {
				response := kosyncRequest(t, h, http.MethodPost, "/kosync/users/create", "", "", body)
				require.Equal(t, http.StatusPaymentRequired, response.Code)
				assert.JSONEq(t, `{"code":2005,"message":"User registration is disabled."}`, response.Body.String())
			})
		}
		withCredential := kosyncRequest(t, h, http.MethodPost, "/kosync/users/create", username, key, `{}`)
		assert.Equal(t, http.StatusPaymentRequired, withCredential.Code)
	})

	t.Run("a session cookie opens nothing under /kosync", func(t *testing.T) {
		response := kosyncRequest(t, h, http.MethodGet, "/kosync/users/auth", "", "", "", aliceCookies...)
		assert.Equal(t, http.StatusUnauthorized, response.Code)
		assert.JSONEq(t, kosyncUnauthorized, response.Body.String())
	})

	t.Run("device headers open no web page", func(t *testing.T) {
		for _, accept := range []string{"text/html", kosyncAccept} {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/devices", nil)
			r.Header.Set("Accept", accept)
			r.Header.Set("X-Auth-User", username)
			r.Header.Set("X-Auth-Key", key)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			assert.NotEqual(t, http.StatusOK, w.Code)
			assert.NotContains(t, w.Body.String(), username)
		}
	})

	t.Run("another owner's Devices authenticate as that owner only", func(t *testing.T) {
		bobCredential, err := devices.IssueDevice(ctx, bob.ID, "Kobo")
		require.NoError(t, err)
		identity, err := devices.AuthenticateDevice(ctx, bobCredential.Device.Username, auth.DeviceKey(bobCredential.Password))
		require.NoError(t, err)
		assert.Equal(t, bob.ID, identity.OwnerID)
		identity, err = devices.AuthenticateDevice(ctx, username, key)
		require.NoError(t, err)
		assert.Equal(t, alice.ID, identity.OwnerID)
		_, err = devices.AuthenticateDevice(ctx, username, auth.DeviceKey(bobCredential.Password))
		require.ErrorIs(t, err, auth.ErrInvalidDeviceCredential)
	})
}

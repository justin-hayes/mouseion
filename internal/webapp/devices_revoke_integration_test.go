//go:build integration

package webapp

import (
	"context"
	"net/http"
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

func TestDevicesRevokeAgainstPostgres(t *testing.T) {
	t.Setenv("MOUSEION_SECRET", "revoke-integration-secret-0123456789")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	authService := auth.New(store, time.Hour)
	devices := auth.NewDeviceService(store)
	alice := createAccount(t, ctx, store, "revoke-alice", "alice-password")
	createAccount(t, ctx, store, "revoke-bob", "bob-password")
	deps := storeDependencies(store)
	deps.Devices = devices
	deps.CalibreLibraries = auth.NewCalibreService(store)
	web := New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: deps, CatalogueSync: fixtures.NewCatalogueSync(fixtures.NewStore()), SessionLifetime: time.Hour})
	h := http.NewServeMux()
	h.Handle(webauth.KosyncPrefix+"/", webauth.NewKosync(devices, store))
	h.Handle("/", web)

	aliceCookies, aliceCSRF := loginCookies(t, h, alice.Username, "alice-password")
	bobCookies, bobCSRF := loginCookies(t, h, "revoke-bob", "bob-password")
	add := func(name string) (id, username, key string) {
		t.Helper()
		body := perform(t, h, http.MethodPost, "/devices", url.Values{"csrf_token": {aliceCSRF}, "name": {name}}, aliceCookies).Body.String()
		username = regexp.MustCompile(`id="device-username">([^<]+)<`).FindStringSubmatch(body)[1]
		password := regexp.MustCompile(`id="device-password">([^<]+)<`).FindStringSubmatch(body)[1]
		list := perform(t, h, http.MethodGet, "/devices", nil, aliceCookies).Body.String()
		id = deviceIDOf(t, list, username)
		return id, username, auth.DeviceKey(password)
	}
	revoke := func(id, token string, cookies []*http.Cookie) int {
		return perform(t, h, http.MethodPost, "/devices/"+id+"/revoke", url.Values{"csrf_token": {token}}, cookies).Code
	}
	id, username, key := add("Palma")
	otherID, _, otherKey := add("Kobo")

	require.Equal(t, http.StatusOK, kosyncRequest(t, h, http.MethodGet, "/kosync/users/auth", username, key, "").Code)

	t.Run("a missing or wrong CSRF token is refused and the Device stays active", func(t *testing.T) {
		for name, token := range map[string]string{"missing": "", "wrong": "wrong"} {
			t.Run(name, func(t *testing.T) {
				require.Equal(t, http.StatusForbidden, revoke(id, token, aliceCookies))
			})
		}
		assert.Equal(t, http.StatusOK, kosyncRequest(t, h, http.MethodGet, "/kosync/users/auth", username, key, "").Code)
	})

	t.Run("another owner's and unknown Devices are not found", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, revoke(id, bobCSRF, bobCookies))
		assert.Equal(t, http.StatusNotFound, revoke("00000000-0000-0000-0000-000000000000", aliceCSRF, aliceCookies))
		assert.Equal(t, http.StatusNotFound, revoke("not-a-uuid", aliceCSRF, aliceCookies))
		assert.Equal(t, http.StatusOK, kosyncRequest(t, h, http.MethodGet, "/kosync/users/auth", username, key, "").Code)
	})

	t.Run("a signed-out request is not served", func(t *testing.T) {
		assert.Equal(t, http.StatusUnauthorized, revoke(id, aliceCSRF, nil))
		assert.Equal(t, http.StatusOK, kosyncRequest(t, h, http.MethodGet, "/kosync/users/auth", username, key, "").Code)
	})

	t.Run("revoking redirects with a message and the next login is refused", func(t *testing.T) {
		response := perform(t, h, http.MethodPost, "/devices/"+id+"/revoke", url.Values{"csrf_token": {aliceCSRF}}, aliceCookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/devices?notice=revoked", response.Header().Get("Location"))
		refused := kosyncRequest(t, h, http.MethodGet, "/kosync/users/auth", username, key, "")
		assert.Equal(t, http.StatusUnauthorized, refused.Code)
		assert.JSONEq(t, kosyncUnauthorized, refused.Body.String())
	})

	t.Run("the Device stays listed as revoked without a Revoke button", func(t *testing.T) {
		page := perform(t, h, http.MethodGet, "/devices?notice=revoked", nil, aliceCookies).Body.String()
		assert.Contains(t, page, "Device revoked.")
		assert.Equal(t, 1, strings.Count(page, "</span>Revoked</span>"))
		assert.Equal(t, 1, strings.Count(page, "</span>Active</span>"))
		assert.NotContains(t, page, "/devices/"+id+"/revoke")
		assert.Contains(t, page, "/devices/"+otherID+"/revoke")
		var revokedAt *time.Time
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT revoked_at FROM devices WHERE id = $1`, id).Scan(&revokedAt))
		assert.NotNil(t, revokedAt)
	})

	t.Run("revoking again is not found", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, revoke(id, aliceCSRF, aliceCookies))
	})

	t.Run("other Devices keep working", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, kosyncRequest(t, h, http.MethodGet, "/kosync/users/auth", usernameOf(t, h, aliceCookies, otherID), otherKey, "").Code)
	})
}

// deviceIDOf returns the id of the listed Device with the username.
func deviceIDOf(t *testing.T, list, username string) string {
	t.Helper()
	for _, record := range strings.Split(list, "<article ")[1:] {
		if strings.Contains(record, "<code>"+username+"</code>") {
			return regexp.MustCompile(`id="device-([0-9a-f-]{36})"`).FindStringSubmatch(record)[1]
		}
	}
	t.Fatalf("no Device %q listed", username)
	return ""
}

func usernameOf(t *testing.T, h http.Handler, cookies []*http.Cookie, id string) string {
	t.Helper()
	list := perform(t, h, http.MethodGet, "/devices", nil, cookies).Body.String()
	for _, record := range strings.Split(list, "<article ")[1:] {
		if strings.Contains(record, `id="device-`+id+`"`) {
			return regexp.MustCompile(`<code>([^<]+)</code>`).FindStringSubmatch(record)[1]
		}
	}
	t.Fatalf("no Device %q listed", id)
	return ""
}

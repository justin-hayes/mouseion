//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCalibreLibraryRevokeAgainstPostgres(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	authService := auth.New(store, time.Hour, time.Now)
	libraries := auth.NewCalibreService(store, time.Now)
	alice := createAccount(t, ctx, store, "cal-revoke-alice", "alice-password")
	createAccount(t, ctx, store, "cal-revoke-bob", "bob-password")
	deps := storeDependencies(store)
	deps.Devices = auth.NewDeviceService(store, time.Now)
	deps.CalibreLibraries = libraries
	web := New(Services{Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: deps, SessionLifetime: time.Hour})
	h := http.NewServeMux()
	h.Handle(webauth.CalibrePrefix+"/", webauth.NewCalibre(libraries, nil, nil))
	h.Handle("/", web)

	aliceCookies, aliceCSRF := loginCookies(t, h, alice.Username, "alice-password")
	bobCookies, bobCSRF := loginCookies(t, h, "cal-revoke-bob", "bob-password")
	add := func(name string) (id, username, key string) {
		t.Helper()
		body := perform(t, h, http.MethodPost, "/devices/calibre-libraries", url.Values{"csrf_token": {aliceCSRF}, "name": {name}}, aliceCookies).Body.String()
		username = regexp.MustCompile(`id="calibre-username">([^<]+)<`).FindStringSubmatch(body)[1]
		password := regexp.MustCompile(`id="calibre-password">([^<]+)<`).FindStringSubmatch(body)[1]
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT id::text FROM calibre_libraries WHERE username = $1`, username).Scan(&id))
		return id, username, password
	}
	revoke := func(id, token string, cookies []*http.Cookie) int {
		return perform(t, h, http.MethodPost, "/devices/calibre-libraries/"+id+"/revoke", url.Values{"csrf_token": {token}}, cookies).Code
	}
	id, username, key := add("Latin Shelf")
	otherID, otherUsername, otherKey := add("Greek Shelf")
	require.Equal(t, http.StatusOK, calibreVersionRequest(t, h, username, key).Code)

	t.Run("a missing or wrong CSRF token is refused and the library stays active", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, revoke(id, "", aliceCookies))
		assert.Equal(t, http.StatusForbidden, revoke(id, "wrong", aliceCookies))
		assert.Equal(t, http.StatusOK, calibreVersionRequest(t, h, username, key).Code)
	})

	t.Run("another owner's and unknown libraries are not found", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, revoke(id, bobCSRF, bobCookies))
		assert.Equal(t, http.StatusNotFound, revoke("00000000-0000-0000-0000-000000000000", aliceCSRF, aliceCookies))
		assert.Equal(t, http.StatusNotFound, revoke("not-a-uuid", aliceCSRF, aliceCookies))
		assert.Equal(t, http.StatusOK, calibreVersionRequest(t, h, username, key).Code)
	})

	t.Run("a signed-out request is not served", func(t *testing.T) {
		assert.Equal(t, http.StatusUnauthorized, revoke(id, aliceCSRF, nil))
		assert.Equal(t, http.StatusOK, calibreVersionRequest(t, h, username, key).Code)
	})

	t.Run("revoking redirects with a message and the plugin is refused", func(t *testing.T) {
		response := perform(t, h, http.MethodPost, "/devices/calibre-libraries/"+id+"/revoke", url.Values{"csrf_token": {aliceCSRF}}, aliceCookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/devices?notice=calibre-revoked", response.Header().Get("Location"))
		refused := calibreVersionRequest(t, h, username, key)
		assert.Equal(t, http.StatusUnauthorized, refused.Code)
		assert.JSONEq(t, calibreUnauthorized, refused.Body.String())
	})

	t.Run("the library stays listed as revoked without a Revoke button", func(t *testing.T) {
		page := perform(t, h, http.MethodGet, "/devices?notice=calibre-revoked", nil, aliceCookies).Body.String()
		assert.Contains(t, page, "Calibre library revoked.")
		assert.NotContains(t, page, "/devices/calibre-libraries/"+id+"/revoke")
		assert.Contains(t, page, "/devices/calibre-libraries/"+otherID+"/revoke")
		assert.Contains(t, page, "</span>Revoked</span>")
		var count int
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM calibre_libraries WHERE id = $1 AND revoked_at IS NOT NULL`, id).Scan(&count))
		assert.Equal(t, 1, count, "the row is kept, not deleted")
	})

	t.Run("revoking again is not found", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, revoke(id, aliceCSRF, aliceCookies))
	})

	t.Run("other libraries keep working", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, calibreVersionRequest(t, h, otherUsername, otherKey).Code)
	})
}

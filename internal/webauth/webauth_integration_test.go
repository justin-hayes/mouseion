//go:build integration

package webauth

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFirstAccountAuthLifecycleAgainstPostgres(t *testing.T) {
	t.Parallel()
	_, service, _ := setup(t)
	ctx := context.Background()
	exists, err := service.HasUsers(ctx)
	require.NoError(t, err)
	assert.False(t, exists, "fresh install already has users")
	u, token, err := service.CreateFirstAccount(ctx, "alice", "alice-password")
	require.NoError(t, err, "create first account: %+v token=%q err=%v", u, token, err)
	require.NotEmpty(t, token, "create first account: %+v token=%q err=%v", u, token, err)
	got, err := service.Authenticate(ctx, token)
	require.NoError(t, err, "authenticate first session: %+v err=%v", got, err)
	assert.Equal(t, u.ID, got.ID, "authenticate first session: %+v err=%v", got, err)
	_, _, err = service.CreateFirstAccount(ctx, "bob", "bob-password")
	assert.ErrorIs(t, err, auth.ErrFirstAccountExists, "second first account: %v", err)
}

func setup(t *testing.T) (*persistence.PostgresStore, *auth.Service, http.Handler) {
	t.Helper()
	ctx := context.Background()
	url, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, url, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "auth store", store.Close)
	s := auth.New(store, time.Hour, time.Now)
	return store, s, New(s, PublicAddress{}, time.Hour)
}

func request(t *testing.T, h http.Handler, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, bytes.NewBufferString(body))
	r.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAuthenticationAndAuthorizationAgainstPostgres(t *testing.T) {
	t.Parallel()
	store, s, h := setup(t)
	ctx := context.Background()
	for _, path := range []string{"/admin/bootstrap", "/admin/users", "/admin/users/someone/reset-password"} {
		w := request(t, h, path, `{}`, nil)
		assert.Equal(t, http.StatusNotFound, w.Code, "removed route %s status=%d", path, w.Code)
	}
	aliceHash := testutil.PasswordHash("alice-password")
	_, err := store.CreateUserWithPassword(ctx, "alice", aliceHash)
	require.NoError(t, err)
	bobHash := testutil.PasswordHash("bob-password")
	bob, err := store.CreateUserWithPassword(ctx, "bob", bobHash)
	require.NoError(t, err)
	t.Run("wrong password is rejected", func(t *testing.T) {
		_, err := s.Login(ctx, "alice", "wrong")
		require.Error(t, err, "wrong password logged in")
	})
	w := request(t, h, "/login", `{"username":"alice","password":"alice-password"}`, nil)
	assert.Equal(t, http.StatusNoContent, w.Code, "login status=%d body=%s", w.Code, w.Body.String())
	cookies := w.Result().Cookies()
	require.Len(t, cookies, 1, "login set no session cookie: body=%s", w.Body.String())
	cookie := cookies[0]
	assert.True(t, cookie.HttpOnly, "unsafe cookie: %+v", cookie)
	assert.Positive(t, cookie.MaxAge, "unsafe cookie: %+v", cookie)
	raw, err := s.Login(ctx, "bob", "bob-password")
	require.NoError(t, err)
	got, err := s.Authenticate(ctx, raw)
	require.NoError(t, err, "bob authenticate: %+v %v", got, err)
	assert.Equal(t, bob.ID, got.ID, "bob authenticate: %+v %v", got, err)
	raw, err = s.Login(ctx, "alice", "alice-password")
	require.NoError(t, err)
	err = s.Logout(ctx, raw)
	require.NoError(t, err)
	_, err = s.Authenticate(ctx, raw)
	assert.Error(t, err, "logout did not invalidate session")
}

func TestSessionCookieRoundTripFollowsPublicAddress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "auth store", store.Close)
	service := auth.New(store, time.Hour, time.Now)
	for _, tc := range []struct {
		name       string
		publicURL  string
		wantName   string
		wantSecure bool
	}{
		{name: "unset", publicURL: "", wantName: CookieName, wantSecure: false},
		{name: "plain HTTP", publicURL: "http://mouseion.example.ts.net", wantName: CookieName, wantSecure: false},
		{name: "HTTPS", publicURL: "https://mouseion.example.ts.net", wantName: "__Host-" + CookieName, wantSecure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			username := "cookie-" + strings.ReplaceAll(strings.ToLower(tc.name), " ", "-")
			_, err := store.CreateUserWithPassword(ctx, username, testutil.PasswordHash("learner-password"))
			require.NoError(t, err)
			address, err := ParsePublicAddress(tc.publicURL)
			require.NoError(t, err)
			h := New(service, address, time.Hour)

			login := request(t, h, "/login", `{"username":"`+username+`","password":"learner-password"}`, nil)
			require.Equal(t, http.StatusNoContent, login.Code, "login body=%s", login.Body.String())
			cookies := login.Result().Cookies()
			require.Len(t, cookies, 1)
			session := cookies[0]
			assert.Equal(t, tc.wantName, session.Name)
			assert.True(t, session.HttpOnly)
			assert.Equal(t, "/", session.Path)
			assert.Empty(t, session.Domain)
			assert.Equal(t, http.SameSiteLaxMode, session.SameSite)
			assert.Equal(t, tc.wantSecure, session.Secure)

			if tc.wantSecure {
				//nolint:gosec // a test request cookie; attributes matter only on responses.
				oldPlain := &http.Cookie{Name: CookieName, Value: session.Value}
				oldLogout := request(t, h, "/logout", "", oldPlain)
				require.Equal(t, http.StatusUnauthorized, oldLogout.Code, "old plain cookie body=%s", oldLogout.Body.String())
			}

			logout := request(t, h, "/logout", "", session)
			require.Equal(t, http.StatusNoContent, logout.Code, "logout body=%s", logout.Body.String())
			cleared := logout.Result().Cookies()
			require.Len(t, cleared, 1)
			assert.Equal(t, tc.wantName, cleared[0].Name)
			assert.Empty(t, cleared[0].Value)
			assert.Negative(t, cleared[0].MaxAge)
			assert.Equal(t, tc.wantSecure, cleared[0].Secure)
			assert.Equal(t, "/", cleared[0].Path)
			assert.Empty(t, cleared[0].Domain)
			_, err = service.Authenticate(ctx, session.Value)
			assert.Error(t, err, "logout invalidated the active session")
		})
	}
}

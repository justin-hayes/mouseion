//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookCoverEndpointServesOnlyTheOwnersBook(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	alice := createAccount(t, ctx, store, "cover-alice", "alice-password")
	bob := createAccount(t, ctx, store, "cover-bob", "bob-password")
	book := seedWebappCover(t, ctx, store, alice.ID, "Retained cover", "cover-v1", []byte("cover bytes"))
	unavailable := seedWebappCover(t, ctx, store, alice.ID, "Unavailable cover", "", nil)

	authService := auth.New(store, time.Hour, time.Now)
	h := New(Services{
		Clock: time.Now,
		Auth:  authService, WebAuth: webauth.New(authService, false, time.Hour), Store: storeDependencies(store),
		Capabilities: readyGerman(), SessionLifetime: time.Hour,
	})
	aliceCookies, _ := loginCookies(t, h, alice.Username, "alice-password")
	bobCookies, _ := loginCookies(t, h, bob.Username, "bob-password")

	active := perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, aliceCookies)
	require.Equal(t, http.StatusOK, active.Code)
	assert.Equal(t, []byte("cover bytes"), active.Body.Bytes())
	assert.Equal(t, `"cover-v1"`, active.Header().Get("ETag"))
	assert.Equal(t, "image/png", active.Header().Get("Content-Type"))
	assert.Equal(t, "private, no-cache", active.Header().Get("Cache-Control"))

	conditionalRequest := httptest.NewRequestWithContext(ctx, http.MethodGet, "/books/"+book.ID+"/cover", nil)
	conditionalRequest.Header.Set("If-None-Match", `"cover-v1"`)
	for _, cookie := range aliceCookies {
		conditionalRequest.AddCookie(cookie)
	}
	conditionalResponse := httptest.NewRecorder()
	h.ServeHTTP(conditionalResponse, conditionalRequest)
	assert.Equal(t, http.StatusNotModified, conditionalResponse.Code)
	assert.Empty(t, conditionalResponse.Body.Bytes())

	missing := perform(t, h, http.MethodGet, "/books/"+uuid.NewString()+"/cover", nil, aliceCookies)
	unavailableResponse := perform(t, h, http.MethodGet, "/books/"+unavailable.ID+"/cover", nil, aliceCookies)
	crossOwner := perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, bobCookies)
	for _, response := range []*httptest.ResponseRecorder{missing, unavailableResponse, crossOwner} {
		assert.Equal(t, http.StatusNotFound, response.Code)
	}
}

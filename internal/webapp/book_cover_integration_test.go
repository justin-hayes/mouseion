//go:build integration

package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/objectstore"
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
	objects := testutil.Garage(t, ctx).Store(t)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(objects))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	alice := createAccount(t, ctx, store, "cover-alice", "alice-password")
	bob := createAccount(t, ctx, store, "cover-bob", "bob-password")
	book := seedWebappCover(t, ctx, store, objects, alice.ID, "Retained cover", "cover-v1", []byte("cover bytes"))
	unavailable := seedWebappCover(t, ctx, store, objects, alice.ID, "Unavailable cover", "", nil)

	authService := auth.New(store, time.Hour, time.Now)
	h := New(Services{
		Clock: time.Now,
		Auth:  authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: storeDependencies(store),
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

// A cover row whose object is missing answers 503 with a plain error body,
// never a broken image or an empty 200, and another learner still gets 404.
func TestBookCoverEndpointAnswers503WhenTheCoverObjectIsMissing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	objects := testutil.Garage(t, ctx).Store(t)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(objects))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	alice := createAccount(t, ctx, store, "missing-cover-alice", "alice-password")
	bob := createAccount(t, ctx, store, "missing-cover-bob", "bob-password")
	body := []byte("cover whose object goes missing")
	book := seedWebappCover(t, ctx, store, objects, alice.ID, "Missing object", "missing-v1", body)
	require.NoError(t, objects.Delete(ctx, objectstore.PrefixCovers+hexSHA256(body)))

	authService := auth.New(store, time.Hour, time.Now)
	h := New(Services{
		Clock: time.Now,
		Auth:  authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: storeDependencies(store),
		Capabilities: readyGerman(), SessionLifetime: time.Hour,
	})
	aliceCookies, _ := loginCookies(t, h, alice.Username, "alice-password")
	bobCookies, _ := loginCookies(t, h, bob.Username, "bob-password")

	response := perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, aliceCookies)
	require.Equal(t, http.StatusServiceUnavailable, response.Code)
	assert.NotEmpty(t, response.Body.String())
	assert.Contains(t, response.Body.String(), "cover unavailable")
	assert.NotContains(t, response.Body.String(), "cover whose object goes missing")

	bobResponse := perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, bobCookies)
	assert.Equal(t, http.StatusNotFound, bobResponse.Code, "another learner still learns nothing about the cover")
}

// failingCoverShell fails the cover lookup with an internal database error.
type failingCoverShell struct {
	ShellStore
}

func (failingCoverShell) GetActiveBookCoverResource(context.Context, string, string) (domain.BookCoverResource, error) {
	return domain.BookCoverResource{}, errors.New("database down")
}

// A database or internal error reading the cover keeps answering 500; only an
// object-store read failure answers 503.
func TestBookCoverEndpointAnswers500WhenTheCoverLookupFailsInternally(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	objects := testutil.Garage(t, ctx).Store(t)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(objects))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	alice := createAccount(t, ctx, store, "internal-cover-alice", "alice-password")
	authService := auth.New(store, time.Hour, time.Now)
	deps := storeDependencies(store)
	deps.Shell = failingCoverShell{ShellStore: deps.Shell}
	h := New(Services{
		Clock: time.Now,
		Auth:  authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: deps,
		Capabilities: readyGerman(), SessionLifetime: time.Hour,
	})
	aliceCookies, _ := loginCookies(t, h, alice.Username, "alice-password")

	response := perform(t, h, http.MethodGet, "/books/"+uuid.NewString()+"/cover", nil, aliceCookies)

	require.Equal(t, http.StatusInternalServerError, response.Code)
}

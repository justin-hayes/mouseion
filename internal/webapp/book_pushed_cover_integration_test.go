//go:build integration

package webapp

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestACopiedCoverIsServedAndAPushReplacesOrKeepsIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	alice := createAccount(t, ctx, store, "pushed-cover-alice", "alice-password")
	bob := createAccount(t, ctx, store, "pushed-cover-bob", "bob-password")
	book := seedWebappCover(t, ctx, store, alice.ID, "Copied", "copied-v1", []byte("copied cover"))
	library, err := store.CreateCalibreLibrary(ctx, alice.ID, "Shelf", "pushed-cover-shelf", "key-hash")
	require.NoError(t, err)
	const calibreUUID = "11111111-2222-3333-4444-555555555555"
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO book_aliases(owner_id, book_id, alias_type, namespace, value)
		VALUES($1, $2, 'calibre_book', 'calibre_uuid', $3)`, alice.ID, book.ID, calibreUUID)
	require.NoError(t, err)
	push := func(cover *domain.PushedCover) {
		t.Helper()
		result, err := store.PushCalibreBook(ctx, domain.CalibrePushBook{
			OwnerID: alice.ID, CalibreLibraryID: library.ID, CalibreUUID: calibreUUID,
			Title: "Copied", Author: "Author", Language: "de",
			File:  domain.LibraryFile{SHA256: strings.Repeat("ab", 32), DocumentDigest: strings.Repeat("d", 32), Size: 10},
			Cover: cover,
		})
		require.NoError(t, err)
		require.Equal(t, book.ID, result.BookID)
	}

	authService := auth.New(store, time.Hour)
	h := New(Services{
		Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: storeDependencies(store),
		Capabilities: readyGerman(), SessionLifetime: time.Hour,
	})
	aliceCookies, _ := loginCookies(t, h, alice.Username, "alice-password")
	bobCookies, _ := loginCookies(t, h, bob.Username, "bob-password")

	t.Run("a never-pushed Book serves its copied cover", func(t *testing.T) {
		served := perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, aliceCookies)
		require.Equal(t, http.StatusOK, served.Code)
		assert.Equal(t, []byte("copied cover"), served.Body.Bytes())
		assert.Equal(t, "image/png", served.Header().Get("Content-Type"))
		assert.Equal(t, `"copied-v1"`, served.Header().Get("ETag"))
	})
	t.Run("the detail reports the copied cover", func(t *testing.T) {
		detail, err := store.GetBookDetail(ctx, alice.ID, book.ID)
		require.NoError(t, err)
		require.Equal(t, domain.BookCover{State: domain.BookCoverAvailable, Width: 2, Height: 3}, detail.Cover)
	})
	t.Run("a push without a cover keeps it", func(t *testing.T) {
		push(nil)
		served := perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, aliceCookies)
		require.Equal(t, http.StatusOK, served.Code)
		assert.Equal(t, []byte("copied cover"), served.Body.Bytes())
		assert.Equal(t, `"copied-v1"`, served.Header().Get("ETag"))
	})
	t.Run("a push with a cover replaces it", func(t *testing.T) {
		push(&domain.PushedCover{MediaType: "image/jpeg", ContentHash: "pushed-v1", Bytes: []byte("pushed cover"), Width: 40, Height: 60})
		served := perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, aliceCookies)
		require.Equal(t, http.StatusOK, served.Code)
		assert.Equal(t, []byte("pushed cover"), served.Body.Bytes())
		assert.Equal(t, "image/jpeg", served.Header().Get("Content-Type"))
		assert.Equal(t, `"pushed-v1"`, served.Header().Get("ETag"))
	})
	t.Run("the detail and Book list report the pushed cover", func(t *testing.T) {
		detail, err := store.GetBookDetail(ctx, alice.ID, book.ID)
		require.NoError(t, err)
		require.Equal(t, domain.BookCover{State: domain.BookCoverAvailable, Width: 40, Height: 60}, detail.Cover)
		books, err := store.ListMyBooksWithEvidence(ctx, alice.ID)
		require.NoError(t, err)
		require.Len(t, books, 1)
		require.Equal(t, detail.Cover, books[0].Cover)
	})
	t.Run("another learner cannot read it", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, bobCookies).Code)
	})
	t.Run("a removed Book's cover is not served", func(t *testing.T) {
		require.NoError(t, store.RemoveBookFromMyBooks(ctx, alice.ID, book.ID))
		assert.Equal(t, http.StatusNotFound, perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, aliceCookies).Code)
	})
}

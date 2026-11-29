//go:build integration

package webapp

import (
	"context"
	"net/http"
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

func TestAPushedCoverIsServedAheadOfACatalogEntryCoverAndReplaced(t *testing.T) {
	t.Setenv("MOUSEION_SECRET", "pushed-cover-endpoint-integration-secret-0123456789")
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	alice := createAccount(t, ctx, store, "pushed-cover-alice", "alice-password")
	bob := createAccount(t, ctx, store, "pushed-cover-bob", "bob-password")
	connection, err := store.CreateOpdsConnection(ctx, alice.ID, domain.OpdsConnection{Name: "Cover catalog", URL: "https://cover.example/opds"})
	require.NoError(t, err)
	observed := time.Now()
	require.NoError(t, store.ReconcileCatalogueIndex(ctx, alice.ID, connection.ID, []domain.CatalogueIndexEntry{
		{ConnectionID: connection.ID, EntryIdentifier: "both", Title: "Both", LanguageTag: "de", EPUBHref: "https://cover.example/a.epub", CoverHref: "https://cover.example/a.png", CoverMediaType: "image/png"},
	}, observed))
	require.NoError(t, store.SaveCatalogEntryCover(ctx, domain.CatalogEntryKey{OwnerID: alice.ID, ConnectionID: connection.ID, EntryIdentifier: "both"}, observed.Truncate(persistence.CatalogEntryCoverFence), "image/png", 2, 3, "entry-v1", []byte("entry cover")))
	added, err := store.AddCatalogueEntry(ctx, alice.ID, connection.ID, "both")
	require.NoError(t, err)
	book := added.Book

	authService := auth.New(store, time.Hour)
	h := New(Services{
		Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: storeDependencies(store),
		Capabilities: readyGerman(), SessionLifetime: time.Hour,
	})
	aliceCookies, _ := loginCookies(t, h, alice.Username, "alice-password")
	bobCookies, _ := loginCookies(t, h, bob.Username, "bob-password")

	before := perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, aliceCookies)
	require.Equal(t, http.StatusOK, before.Code)
	require.Equal(t, []byte("entry cover"), before.Body.Bytes())

	require.NoError(t, savePushedCover(ctx, store, alice.ID, book.ID, domain.PushedCover{MediaType: "image/jpeg", ContentHash: "pushed-v1", Bytes: []byte("pushed cover"), Width: 40, Height: 60}))

	t.Run("the endpoint serves the pushed cover", func(t *testing.T) {
		served := perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, aliceCookies)
		require.Equal(t, http.StatusOK, served.Code)
		assert.Equal(t, []byte("pushed cover"), served.Body.Bytes())
		assert.Equal(t, "image/jpeg", served.Header().Get("Content-Type"))
		assert.Equal(t, `"pushed-v1"`, served.Header().Get("ETag"))
	})
	t.Run("Reading and Book detail present the pushed cover's dimensions", func(t *testing.T) {
		detail, err := store.GetBookDetail(ctx, alice.ID, book.ID)
		require.NoError(t, err)
		assert.Equal(t, domain.BookCover{State: domain.BookCoverAvailable, Width: 40, Height: 60}, detail.Cover)
		books, err := store.ListMyBooksWithEvidence(ctx, alice.ID)
		require.NoError(t, err)
		require.Len(t, books, 1)
		assert.Equal(t, detail.Cover, books[0].Cover)
	})
	t.Run("another learner cannot read it", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, bobCookies).Code)
	})
	t.Run("a later cover replaces it", func(t *testing.T) {
		require.NoError(t, savePushedCover(ctx, store, alice.ID, book.ID, domain.PushedCover{MediaType: "image/png", ContentHash: "pushed-v2", Bytes: []byte("newer cover"), Width: 10, Height: 20}))
		served := perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, aliceCookies)
		assert.Equal(t, []byte("newer cover"), served.Body.Bytes())
		detail, err := store.GetBookDetail(ctx, alice.ID, book.ID)
		require.NoError(t, err)
		assert.Equal(t, domain.BookCover{State: domain.BookCoverAvailable, Width: 10, Height: 20}, detail.Cover)
	})
	t.Run("a removed Book's pushed cover is not served", func(t *testing.T) {
		require.NoError(t, store.RemoveBookFromMyBooks(ctx, alice.ID, book.ID))
		assert.Equal(t, http.StatusNotFound, perform(t, h, http.MethodGet, "/books/"+book.ID+"/cover", nil, aliceCookies).Code)
	})
}

// savePushedCover stores a Book's pushed cover as a push would.
func savePushedCover(ctx context.Context, store *persistence.PostgresStore, owner, bookID string, cover domain.PushedCover) error {
	_, err := store.Pool().Exec(ctx, `INSERT INTO book_pushed_covers (owner_id, book_id, media_type, width, height, content_hash, bytes)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (owner_id, book_id) DO UPDATE SET media_type = EXCLUDED.media_type, width = EXCLUDED.width, height = EXCLUDED.height, content_hash = EXCLUDED.content_hash, bytes = EXCLUDED.bytes`,
		owner, bookID, cover.MediaType, cover.Width, cover.Height, cover.ContentHash, cover.Bytes)
	return err
}

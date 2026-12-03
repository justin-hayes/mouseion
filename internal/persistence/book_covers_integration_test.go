//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// coverStoreFixture is one owner with a store and helpers that seed a Book's
// own cover row, the shape migration 124 copies a selected Catalog-entry image
// into (ADR 0147). Nothing else writes it in these tests, so the row is
// inserted directly.
type coverStoreFixture struct {
	t     *testing.T
	ctx   context.Context
	store *PostgresStore
	owner string
}

func newCoverStoreFixture(t *testing.T, ownerName string) *coverStoreFixture {
	t.Helper()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, ownerName, false)
	require.NoError(t, err)
	return &coverStoreFixture{t: t, ctx: ctx, store: store, owner: owner.ID}
}

// bookWithCover seeds a To Read Book with the Book's own cover row: the image
// migration 124 copied from its selected Catalog entry, or one a push wrote.
func (f *coverStoreFixture) bookWithCover(name, body string) string {
	f.t.Helper()
	book, err := f.store.CreateBook(f.ctx, domain.Book{OwnerID: f.owner, Title: "Title " + name, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(f.t, err)
	if body == "" {
		return book.ID
	}
	_, err = f.store.Pool().Exec(f.ctx, `
		INSERT INTO book_pushed_covers(owner_id, book_id, media_type, width, height, content_hash, bytes)
		VALUES($1, $2, 'image/png', 4, 6, $3, $4)`, f.owner, book.ID, "hash-"+body, []byte(body))
	require.NoError(f.t, err)
	return book.ID
}

// bookWithSelectedCatalogCover seeds a To Read Book that selected an available
// Catalog-entry image before the copy migration. A pushed Book never reads it.
func (f *coverStoreFixture) bookWithSelectedCatalogCover(name, body string) string {
	f.t.Helper()
	connection := insertTestConnection(f.t, f.ctx, f.store.Pool(), f.owner, name)
	book, err := seedCatalogueBook(f.t, f.ctx, f.store, f.owner, connection.ID, "entry", "Title "+name, "", "de")
	require.NoError(f.t, err)
	_, err = f.store.Pool().Exec(f.ctx, `
		INSERT INTO catalog_entry_covers(owner_id, connection_id, entry_identifier, state, advertised_at, media_type, width, height, content_hash, bytes)
		VALUES($1, $2, 'entry', 'available', now(), 'image/png', 4, 6, $3, $4)`, f.owner, connection.ID, "hash-"+body, []byte(body))
	require.NoError(f.t, err)
	_, err = f.store.Pool().Exec(f.ctx, `
		INSERT INTO book_covers(owner_id, book_id, selected_connection_id, selected_source_identifier)
		VALUES($1, $2, $3, 'entry')`, f.owner, book.ID, connection.ID)
	require.NoError(f.t, err)
	return book.ID
}

func (f *coverStoreFixture) pushed(bookID string) {
	f.t.Helper()
	library, err := f.store.CreateCalibreLibrary(f.ctx, f.owner, "Shelf", "cover-"+bookID[:8], "key-hash")
	require.NoError(f.t, err)
	_, err = f.store.Pool().Exec(f.ctx, `INSERT INTO book_push_provenance(owner_id, book_id, calibre_library_id) VALUES ($1,$2,$3)`, f.owner, bookID, library.ID)
	require.NoError(f.t, err)
}

func (f *coverStoreFixture) state(bookID string) string {
	f.t.Helper()
	cover, err := f.store.GetBookCover(f.ctx, f.owner, bookID)
	require.NoError(f.t, err)
	return cover.State
}

func (f *coverStoreFixture) bytes(bookID string) string {
	f.t.Helper()
	resource, err := f.store.GetBookCoverResource(f.ctx, f.owner, bookID)
	require.NoError(f.t, err)
	return string(resource.Bytes)
}

func TestBookCoverEndpointReadRequiresActiveMembershipAndOwner(t *testing.T) {
	t.Parallel()
	f := newCoverStoreFixture(t, "membership-owner")
	bookID := f.bookWithCover("Cover", "image")

	resource, err := f.store.GetActiveBookCoverResource(f.ctx, f.owner, bookID)
	require.NoError(t, err)
	assert.Equal(t, "image", string(resource.Bytes))
	other, err := f.store.CreateUser(f.ctx, "other-cover-owner", false)
	require.NoError(t, err)
	_, err = f.store.GetActiveBookCoverResource(f.ctx, other.ID, bookID)
	require.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, f.store.RemoveBookFromMyBooks(f.ctx, f.owner, bookID))
	_, err = f.store.GetActiveBookCoverResource(f.ctx, f.owner, bookID)
	require.ErrorIs(t, err, ErrNotFound)
	assert.Equal(t, "image", f.bytes(bookID), "removal keeps the retained cover")
}

// A Book that selected a Catalog cover and is then pushed shows no Catalog
// cover: not its state, not its image. Its own pushed cover is the only one it
// shows (ADR 0144).
func TestAPushedBookShowsNoCatalogCoverItSelectedBeforeThePush(t *testing.T) {
	t.Parallel()
	f := newCoverStoreFixture(t, "pushed-after-cover-owner")
	book := f.bookWithSelectedCatalogCover("Catalog first", "catalog-image")
	require.Equal(t, "available", f.state(book))
	f.pushed(book)

	assert.Equal(t, "none", f.state(book), "a pushed Book with no pushed cover shows none")
	_, err := f.store.GetBookCoverResource(f.ctx, f.owner, book)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.store.GetActiveBookCoverResource(f.ctx, f.owner, book)
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, savePushedCover(f.ctx, f.store.queries(), f.owner, book, &domain.PushedCover{MediaType: "image/png", ContentHash: "h", Bytes: []byte("pushed"), Width: 2, Height: 3}))
	assert.Equal(t, "available", f.state(book))
	assert.Equal(t, "pushed", f.bytes(book))
}

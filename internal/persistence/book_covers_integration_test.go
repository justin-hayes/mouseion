//go:build integration

package persistence

import (
	"context"
	"strings"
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
	owner, err := store.CreateUser(ctx, ownerName)
	require.NoError(t, err)
	return &coverStoreFixture{t: t, ctx: ctx, store: store, owner: owner.ID}
}

// bookWithCover seeds a To Read Book with the Book's own cover row: the image
// migration 124 copied from its selected Catalog entry, or one a push wrote.
func (f *coverStoreFixture) bookWithCover(name, body string) string {
	f.t.Helper()
	book, err := f.store.CreateBook(f.ctx, domain.Book{OwnerID: f.owner, Title: "Title " + name, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
	require.NoError(f.t, err)
	if body == "" {
		return book.ID
	}
	key := coverObjectKey([]byte(body))
	require.NoError(f.t, f.store.objects.Put(f.ctx, key, []byte(body)))
	_, err = f.store.Pool().Exec(f.ctx, `
		INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes_object_key)
		VALUES($1, $2, 'image/png', 4, 6, $3, $4)`, f.owner, book.ID, "hash-"+body, key)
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

func (f *coverStoreFixture) state(bookID string) domain.BookCoverState {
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

func TestBookCoverEndpointReadRequiresTheOwner(t *testing.T) {
	t.Parallel()
	f := newCoverStoreFixture(t, "cover-owner")
	bookID := f.bookWithCover("Cover", "image")

	resource, err := f.store.GetActiveBookCoverResource(f.ctx, f.owner, bookID)
	require.NoError(t, err)
	assert.Equal(t, "image", string(resource.Bytes))
	other, err := f.store.CreateUser(f.ctx, "other-cover-owner")
	require.NoError(t, err)
	_, err = f.store.GetActiveBookCoverResource(f.ctx, other.ID, bookID)
	require.ErrorIs(t, err, ErrNotFound)
}

// A Book shows only the cover on the Book. Push provenance no longer hides a
// Catalog-entry cover: that branch went with the entry store (000127), and a
// cover migration 124 copied from the Catalog is the Book's own image, so it
// stays until a push replaces it.
func TestAPushedBookShowsItsOwnCover(t *testing.T) {
	t.Parallel()
	f := newCoverStoreFixture(t, "pushed-after-cover-owner")
	book := f.bookWithCover("Own cover", "own-image")
	require.Equal(t, domain.BookCoverAvailable, f.state(book))
	f.pushed(book)

	assert.Equal(t, domain.BookCoverAvailable, f.state(book), "push provenance does not hide the Book's own cover")
	assert.Equal(t, "own-image", f.bytes(book))

	require.NoError(t, savePushedCover(f.ctx, f.store.objects, f.store.queries(), f.owner, book, &domain.PushedCover{MediaType: "image/png", ContentHash: "h", Bytes: []byte("pushed"), Width: 2, Height: 3}))
	assert.Equal(t, domain.BookCoverAvailable, f.state(book))
	assert.Equal(t, "pushed", f.bytes(book))
}

// A cover row whose referenced object is missing is a storage failure, not an
// absent cover: callers must see a non-ErrNotFound error so the route answers
// 503 instead of 404 or an empty image.
func TestBookCoverResourceMissingObjectIsAStorageFailure(t *testing.T) {
	t.Parallel()
	f := newCoverStoreFixture(t, "missing-cover-object-owner")
	bookID := f.bookWithCover("Missing object", "image")
	require.NoError(t, f.store.objects.Delete(f.ctx, coverObjectKey([]byte("image"))))

	_, err := f.store.GetBookCoverResource(f.ctx, f.owner, bookID)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrNotFound)
	_, err = f.store.GetActiveBookCoverResource(f.ctx, f.owner, bookID)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrNotFound)

	// The metadata projection still reports the row, and another learner
	// still sees no cover row at all.
	assert.Equal(t, domain.BookCoverAvailable, f.state(bookID))
	other, err := f.store.CreateUser(f.ctx, "missing-cover-object-other")
	require.NoError(t, err)
	_, err = f.store.GetActiveBookCoverResource(f.ctx, other.ID, bookID)
	require.ErrorIs(t, err, ErrNotFound)
}

// Inline cover bytes written before the backfill still resolve, so an old
// database reads covers before the startup copy runs.
func TestBookCoverResourceReadsInlineBytesWhenNoReferenceIsSet(t *testing.T) {
	t.Parallel()
	f := newCoverStoreFixture(t, "inline-cover-owner")
	book, err := f.store.CreateBook(f.ctx, domain.Book{OwnerID: f.owner, Title: "Inline", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
	require.NoError(t, err)
	_, err = f.store.Pool().Exec(f.ctx, `
		INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes)
		VALUES($1, $2, 'image/png', 4, 6, 'inline-hash', $3)`, f.owner, book.ID, []byte("inline image"))
	require.NoError(t, err)

	assert.Equal(t, "inline image", f.bytes(book.ID))
}

// A rolled-back Push leaves no cover reference: the object was written to the
// bucket before the transaction failed on the row write, so only an orphan
// object remains for the sweep.
func TestRolledBackPushLeavesNoCoverReference(t *testing.T) {
	t.Parallel()
	f := newCoverStoreFixture(t, "rollback-cover-owner")
	library, err := f.store.CreateCalibreLibrary(f.ctx, f.owner, "Shelf", "rollback-cover-shelf", "key-hash")
	require.NoError(t, err)
	coverBytes := []byte("rolled back cover")
	_, err = f.store.PushCalibreBook(f.ctx, domain.CalibrePushBook{
		OwnerID: f.owner, CalibreLibraryID: library.ID, CalibreUUID: "11111111-2222-3333-4444-555555555555",
		Title: "Rollback", Author: "Author", Language: "de",
		File: domain.LibraryFile{SHA256: strings.Repeat("ab", 32), DocumentDigest: strings.Repeat("d", 32), Size: 10},
		// Whitespace passes the persistence guard but violates the cover
		// table's btrim(media_type) check, failing the upsert after the object
		// put and rolling the whole Push back.
		Cover: &domain.PushedCover{MediaType: "   ", ContentHash: "hash", Bytes: coverBytes, Width: 4, Height: 6},
	})
	require.Error(t, err)

	var covers, books int
	require.NoError(t, f.store.Pool().QueryRow(f.ctx, `SELECT count(*) FROM book_covers WHERE owner_id = $1`, f.owner).Scan(&covers))
	require.NoError(t, f.store.Pool().QueryRow(f.ctx, `SELECT count(*) FROM books WHERE owner_id = $1`, f.owner).Scan(&books))
	assert.Zero(t, covers, "a rolled-back Push leaves no cover row or reference")
	assert.Zero(t, books, "the whole Push transaction rolled back")

	// The object put before the failed commit may stay in the bucket as an
	// orphan; it is never referenced by a row.
	_, err = f.store.objects.Get(f.ctx, coverObjectKey(coverBytes))
	require.NoError(t, err)
}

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

// catalogEntryCoverSelectionMigration retires the Catalog-entry cover
// selection and renames book_pushed_covers to book_covers (ticket #3162).
const catalogEntryCoverSelectionMigration = 127

// coverSelectionConnection is the owner-scoped connection identity the
// Catalog-entry cover tables are keyed by; no table references opds_connections
// and nothing fetches it in this test.
const coverSelectionConnection = "11111111-1111-1111-1111-111111111111"

// TestCatalogEntryCoverSelectionRetirementKeepsBookCovers seeds every cover
// shape a Book can have before the drop, runs migration 127, and proves each
// Book resolves to the cover it had while the retired tables are gone.
func TestCatalogEntryCoverSelectionRetirementKeepsBookCovers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, catalogEntryCoverSelectionMigration)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "cover-selection-drop-owner", false)
	require.NoError(t, err)

	exec := func(query string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	newBook := func(title string) string {
		book, err := store.CreateBook(ctx, domain.Book{
			OwnerID: owner.ID, Title: title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
			LanguageState: domain.LanguageChosen, LanguageTag: "de",
		})
		require.NoError(t, err)
		return book.ID
	}
	entryCover := func(entry, state string) {
		if state == "available" {
			exec(`INSERT INTO catalog_entry_covers(owner_id, connection_id, entry_identifier, state, advertised_at, media_type, content_hash, width, height, bytes)
				VALUES ($1, $2, $3, 'available', now(), 'image/png', $4, 4, 6, $5)`,
				owner.ID, coverSelectionConnection, entry, "hash-"+entry, []byte(entry+" bytes"))
			return
		}
		exec(`INSERT INTO catalog_entry_covers(owner_id, connection_id, entry_identifier, state, advertised_at, failure_reason)
			VALUES ($1, $2, $3, $4, now(), 'fetch failed')`, owner.ID, coverSelectionConnection, entry, state)
	}
	selectEntry := func(book, entry string) {
		exec(`INSERT INTO book_covers(owner_id, book_id, selected_connection_id, selected_source_identifier)
			VALUES ($1, $2, $3, $4)`, owner.ID, book, coverSelectionConnection, entry)
	}
	pushedCover := func(book, mediaType, hash, body string, width, height int) {
		exec(`INSERT INTO book_pushed_covers(owner_id, book_id, media_type, width, height, content_hash, bytes)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, owner.ID, book, mediaType, width, height, hash, []byte(body))
	}
	library, err := store.CreateCalibreLibrary(ctx, owner.ID, "Shelf", "cover-selection-shelf", "key-hash")
	require.NoError(t, err)

	// A Book whose cover a push wrote.
	pushed := newBook("Pushed cover")
	pushedCover(pushed, "image/gif", "pushed-hash", "pushed bytes", 2, 3)
	// A never-pushed Book whose available selected image 000124 copied.
	copied := newBook("Copied cover")
	entryCover("entry-copied", "available")
	selectEntry(copied, "entry-copied")
	pushedCover(copied, "image/png", "hash-entry-copied", "entry-copied bytes", 4, 6)
	// A pushed Book that selected an available image: 000124 skips it, the Book
	// has no per-Book row, and the guard's never-pushed condition does not
	// count it.
	pushedSelected := newBook("Pushed selection")
	entryCover("entry-pushed", "available")
	selectEntry(pushedSelected, "entry-pushed")
	exec(`INSERT INTO book_push_provenance(owner_id, book_id, calibre_library_id) VALUES ($1, $2, $3)`, owner.ID, pushedSelected, library.ID)
	// Selections with no image to show: pending, unavailable, and none at all.
	pending := newBook("Pending selection")
	entryCover("entry-pending", "pending")
	selectEntry(pending, "entry-pending")
	unavailable := newBook("Unavailable selection")
	entryCover("entry-unavailable", "unavailable")
	selectEntry(unavailable, "entry-unavailable")
	noSelection := newBook("No selection")

	type formedCover struct {
		state, mediaType, hash string
		width, height          int
		bytes                  []byte
	}
	before := map[string]formedCover{}
	for book, want := range map[string]formedCover{
		pushed:         {state: "available", mediaType: "image/gif", hash: "pushed-hash", width: 2, height: 3, bytes: []byte("pushed bytes")},
		copied:         {state: "available", mediaType: "image/png", hash: "hash-entry-copied", width: 4, height: 6, bytes: []byte("entry-copied bytes")},
		pushedSelected: {state: "none"},
		pending:        {state: "pending"},
		unavailable:    {state: "unavailable"},
		noSelection:    {state: "none"},
	} {
		var state string
		var width, height int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT state, width, height FROM book_cover_states
			WHERE owner_id = $1 AND book_id = $2`, owner.ID, book).Scan(&state, &width, &height))
		require.Equal(t, want.state, state, book)
		if want.state == "available" {
			require.Equal(t, want.width, width)
			require.Equal(t, want.height, height)
			var mediaType, hash string
			var bytes []byte
			require.NoError(t, pool.QueryRow(ctx, `
				SELECT media_type, content_hash, bytes FROM book_pushed_covers
				WHERE owner_id = $1 AND book_id = $2`, owner.ID, book).Scan(&mediaType, &hash, &bytes))
			require.Equal(t, want.mediaType, mediaType)
			require.Equal(t, want.hash, hash)
			require.Equal(t, want.bytes, bytes)
		}
		before[book] = want
	}

	moveApplicationMigrationsTo(t, databaseURL, catalogEntryCoverSelectionMigration)

	t.Run("a Book with a cover keeps its state, size and bytes", func(t *testing.T) {
		for _, book := range []string{pushed, copied} {
			want := before[book]
			cover, err := store.GetBookCover(ctx, owner.ID, book)
			require.NoError(t, err)
			require.Equal(t, want.state, cover.State, book)
			require.Equal(t, want.width, cover.Width, book)
			require.Equal(t, want.height, cover.Height, book)
			resource, err := store.GetBookCoverResource(ctx, owner.ID, book)
			require.NoError(t, err)
			require.Equal(t, want.mediaType, resource.MediaType, book)
			require.Equal(t, want.hash, resource.ContentHash, book)
			require.Equal(t, want.bytes, resource.Bytes, book)
			var state string
			var width, height int
			require.NoError(t, pool.QueryRow(ctx, `
				SELECT book_cover_state, book_cover_width, book_cover_height
				FROM my_books_evidence WHERE book_id = $1`, book).Scan(&state, &width, &height))
			require.Equal(t, want.state, state, "my_books_evidence reads the replaced view")
			require.Equal(t, want.width, width)
			require.Equal(t, want.height, height)
		}
	})
	t.Run("a selection with no image reports no cover", func(t *testing.T) {
		// Pending and unavailable selections had no image, a pushed Book never
		// reads them, and the spec requires those Books to show no cover now
		// that nothing can resolve them.
		for _, book := range []string{pushedSelected, pending, unavailable, noSelection} {
			cover, err := store.GetBookCover(ctx, owner.ID, book)
			require.NoError(t, err)
			require.Equal(t, domain.BookCover{State: domain.BookCoverNone}, cover, book)
			_, err = store.GetBookCoverResource(ctx, owner.ID, book)
			require.ErrorIs(t, err, ErrNotFound, book)
		}
	})
	t.Run("the retired tables are gone and the per-Book columns remain", func(t *testing.T) {
		var retiredTables int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'public' AND c.relname IN ('book_pushed_covers', 'catalog_entry_covers')`).Scan(&retiredTables))
		assert.Zero(t, retiredTables)

		var columns int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'book_covers'
			  AND column_name IN ('owner_id', 'book_id', 'media_type', 'width', 'height', 'content_hash', 'bytes', 'updated_at')`).Scan(&columns))
		assert.Equal(t, 8, columns, "book_covers has the pushed cover shape")
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'book_covers'
			  AND column_name IN ('selected_connection_id', 'selected_source_identifier')`).Scan(&columns))
		assert.Zero(t, columns, "the selection pointer is gone")

		var constraints int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM pg_constraint
			WHERE conname IN ('book_covers_pkey', 'book_covers_book_fkey', 'book_covers_data_check')`).Scan(&constraints))
		assert.Equal(t, 3, constraints, "the renamed constraints match the new name")
	})
	t.Run("a write through the store lands in book_covers and the view reports it", func(t *testing.T) {
		book := newBook("Written after the drop")
		require.NoError(t, savePushedCover(ctx, store.queries(), owner.ID, book, &domain.PushedCover{
			MediaType: "image/jpeg", ContentHash: "after-drop", Bytes: []byte("after drop"), Width: 10, Height: 15,
		}))
		var mediaType, hash string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT media_type, content_hash FROM book_covers
			WHERE owner_id = $1 AND book_id = $2`, owner.ID, book).Scan(&mediaType, &hash))
		assert.Equal(t, "image/jpeg", mediaType)
		assert.Equal(t, "after-drop", hash)
		cover, err := store.GetBookCover(ctx, owner.ID, book)
		require.NoError(t, err)
		assert.Equal(t, domain.BookCover{State: domain.BookCoverAvailable, Width: 10, Height: 15}, cover)
	})
}

// TestCatalogEntryCoverSelectionRetirementRefusesAnUncopiedCover proves the
// guard: a never-pushed Book whose available selected image has no per-Book row
// raises and leaves every pre-migration table and row unchanged.
func TestCatalogEntryCoverSelectionRetirementRefusesAnUncopiedCover(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, catalogEntryCoverSelectionMigration)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "cover-selection-guard-owner", false)
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Uncopied cover", MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState: domain.LanguageChosen, LanguageTag: "de",
	})
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO catalog_entry_covers(owner_id, connection_id, entry_identifier, state, advertised_at, media_type, content_hash, width, height, bytes)
		VALUES ($1, $2, 'entry-uncopied', 'available', now(), 'image/png', 'entry-hash', 4, 6, '\x696d616765')`,
		owner.ID, coverSelectionConnection)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO book_covers(owner_id, book_id, selected_connection_id, selected_source_identifier)
		VALUES ($1, $2, $3, 'entry-uncopied')`, owner.ID, book.ID, coverSelectionConnection)
	require.NoError(t, err)

	err = migrateApplicationTo(databaseURL, catalogEntryCoverSelectionMigration)
	require.Error(t, err, "the guard refuses to drop an uncopied available cover")

	var selections int
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT count(*) FROM book_covers WHERE owner_id = $1 AND book_id = $2`, owner.ID, book.ID).Scan(&selections))
	assert.Equal(t, 1, selections, "the failed migration changed no selection")
	var entryCovers int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM catalog_entry_covers WHERE owner_id = $1`, owner.ID).Scan(&entryCovers))
	assert.Equal(t, 1, entryCovers, "the failed migration changed no entry image")
	var pushedTable bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.book_pushed_covers') IS NOT NULL`).Scan(&pushedTable))
	assert.True(t, pushedTable, "the failed migration renamed nothing")
}

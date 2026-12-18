//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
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
	databaseURL, pool := postgresBefore(t, ctx, catalogEntryCoverSelectionMigration)
	store := openIntegrationStore(t, ctx, databaseURL)
	defaultRetiredBookLanguageState(t, ctx, pool)
	owner, err := store.CreateUser(ctx, "cover-selection-drop-owner")
	require.NoError(t, err)

	exec := func(query string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	newBook := func(title string) string {
		book, err := store.CreateBook(ctx, domain.Book{
			OwnerID: owner.ID, Title: title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
			LanguageTag: "de",
		})
		require.NoError(t, err)
		// The new writers stopped filling book_membership, but this schema's
		// my_books_evidence view still joins it and the assertions read the view.
		insertLegacyActiveMembership(t, ctx, pool, owner.ID, book.ID)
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
	for _, tc := range []struct {
		name string
		book string
		want formedCover
	}{
		{"a pushed cover", pushed, formedCover{state: "available", mediaType: "image/gif", hash: "pushed-hash", width: 2, height: 3, bytes: []byte("pushed bytes")}},
		{"a copied cover", copied, formedCover{state: "available", mediaType: "image/png", hash: "hash-entry-copied", width: 4, height: 6, bytes: []byte("entry-copied bytes")}},
		{"a pushed selection", pushedSelected, formedCover{state: "none"}},
		{"a pending selection", pending, formedCover{state: "pending"}},
		{"an unavailable selection", unavailable, formedCover{state: "unavailable"}},
		{"no selection", noSelection, formedCover{state: "none"}},
	} {
		t.Run(tc.name+" before the migration", func(t *testing.T) {
			var state string
			var width, height int
			require.NoError(t, pool.QueryRow(ctx, `
				SELECT state, width, height FROM book_cover_states
				WHERE owner_id = $1 AND book_id = $2`, owner.ID, tc.book).Scan(&state, &width, &height))
			require.Equal(t, tc.want.state, state)
			if tc.want.state == "available" {
				require.Equal(t, tc.want.width, width)
				require.Equal(t, tc.want.height, height)
				var mediaType, hash string
				var bytes []byte
				require.NoError(t, pool.QueryRow(ctx, `
					SELECT media_type, content_hash, bytes FROM book_pushed_covers
					WHERE owner_id = $1 AND book_id = $2`, owner.ID, tc.book).Scan(&mediaType, &hash, &bytes))
				require.Equal(t, tc.want.mediaType, mediaType)
				require.Equal(t, tc.want.hash, hash)
				require.Equal(t, tc.want.bytes, bytes)
			}
			before[tc.book] = tc.want
		})
	}

	moveApplicationMigrationsTo(t, databaseURL, catalogEntryCoverSelectionMigration)

	for name, book := range map[string]string{"a pushed cover": pushed, "a copied cover": copied} {
		t.Run(name+" keeps its state, size and bytes", func(t *testing.T) {
			want := before[book]
			var mediaType, hash string
			var rowWidth, rowHeight int
			var rowBytes []byte
			cover, err := store.GetBookCover(ctx, owner.ID, book)
			require.NoError(t, err)
			require.Equal(t, want.state, string(cover.State))
			require.Equal(t, want.width, cover.Width)
			require.Equal(t, want.height, cover.Height)
			// This test builds at schema 127, before migration 166 added
			// bytes_object_key; the store's resource query names the new
			// column, so read the era's book_covers row directly.
			require.NoError(t, pool.QueryRow(ctx, `
				SELECT media_type, content_hash, width, height, bytes FROM book_covers
				WHERE owner_id = $1 AND book_id = $2`, owner.ID, book).Scan(&mediaType, &hash, &rowWidth, &rowHeight, &rowBytes))
			require.Equal(t, want.mediaType, mediaType)
			require.Equal(t, want.hash, hash)
			require.Equal(t, want.width, rowWidth)
			require.Equal(t, want.height, rowHeight)
			require.Equal(t, want.bytes, rowBytes)
			var state string
			var width, height int
			require.NoError(t, pool.QueryRow(ctx, `
				SELECT book_cover_state, book_cover_width, book_cover_height
				FROM my_books_evidence WHERE book_id = $1`, book).Scan(&state, &width, &height))
			require.Equal(t, want.state, state, "my_books_evidence reads the replaced view")
			require.Equal(t, want.width, width)
			require.Equal(t, want.height, height)
		})
	}
	// Pending and unavailable selections had no image, a pushed Book never
	// reads them, and the spec requires those Books to show no cover now that
	// nothing can resolve them.
	for name, book := range map[string]string{
		"a pushed selection":       pushedSelected,
		"a pending selection":      pending,
		"an unavailable selection": unavailable,
		"no selection":             noSelection,
	} {
		t.Run(name+" reports no cover", func(t *testing.T) {
			cover, err := store.GetBookCover(ctx, owner.ID, book)
			require.NoError(t, err)
			require.Equal(t, domain.BookCover{State: domain.BookCoverNone}, cover)
			var rows int
			require.NoError(t, pool.QueryRow(ctx, `
				SELECT count(*) FROM book_covers WHERE owner_id = $1 AND book_id = $2`, owner.ID, book).Scan(&rows))
			require.Zero(t, rows)
		})
	}
	t.Run("the retired tables are gone", func(t *testing.T) {
		var retiredTables int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'public' AND c.relname IN ('book_pushed_covers', 'catalog_entry_covers')`).Scan(&retiredTables))
		require.Zero(t, retiredTables)
	})
	t.Run("book_covers has the pushed cover shape", func(t *testing.T) {
		var columns int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'book_covers'
			  AND column_name IN ('owner_id', 'book_id', 'media_type', 'width', 'height', 'content_hash', 'bytes', 'updated_at')`).Scan(&columns))
		require.Equal(t, 8, columns)
	})
	t.Run("the selection pointer is gone", func(t *testing.T) {
		var columns int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'book_covers'
			  AND column_name IN ('selected_connection_id', 'selected_source_identifier')`).Scan(&columns))
		require.Zero(t, columns)
	})
	t.Run("the renamed constraints match the new name", func(t *testing.T) {
		var constraints int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM pg_constraint
			WHERE conname IN ('book_covers_pkey', 'book_covers_book_fkey', 'book_covers_data_check')`).Scan(&constraints))
		require.Equal(t, 3, constraints)
	})
	t.Run("a cover row written at this schema is reported by the view", func(t *testing.T) {
		book := newBook("Written after the drop")
		// At schema 127 the store's upsert names migration 166's object
		// reference column, so write the era's bytea row directly.
		_, err := pool.Exec(ctx, `
			INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes)
			VALUES($1, $2, 'image/jpeg', 10, 15, 'after-drop', $3)`, owner.ID, book, []byte("after drop"))
		require.NoError(t, err)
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
	databaseURL, pool := postgresBefore(t, ctx, catalogEntryCoverSelectionMigration)
	store := openIntegrationStore(t, ctx, databaseURL)
	defaultRetiredBookLanguageState(t, ctx, pool)
	owner, err := store.CreateUser(ctx, "cover-selection-guard-owner")
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Uncopied cover", MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageTag: "de",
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

	t.Run("the failed migration changed no selection", func(t *testing.T) {
		var selections int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM book_covers WHERE owner_id = $1 AND book_id = $2`, owner.ID, book.ID).Scan(&selections))
		require.Equal(t, 1, selections)
	})
	t.Run("the failed migration changed no entry image", func(t *testing.T) {
		var entryCovers int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM catalog_entry_covers WHERE owner_id = $1`, owner.ID).Scan(&entryCovers))
		require.Equal(t, 1, entryCovers)
	})
	t.Run("the failed migration renamed nothing", func(t *testing.T) {
		var pushedTable bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.book_pushed_covers') IS NOT NULL`).Scan(&pushedTable))
		require.True(t, pushedTable)
	})
}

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

// retireCatalogueEntryAliasesMigration retires the catalog-entry Book alias
// type (spec #3020, ticket #3160). Tests build the schema before it and then
// migrate to it, or attempt to.
const retireCatalogueEntryAliasesMigration uint = 125

// TestRetireCatalogueEntryAliasesMigration runs the structural migration over
// a database with both surviving alias kinds and every kind of row it must
// leave alone: a Book, its aliases, a preparation failure and a selected cover.
func TestRetireCatalogueEntryAliasesMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, retireCatalogueEntryAliasesMigration)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	defaultRetiredBookLanguageState(t, ctx, pool)

	owner, err := store.CreateUser(ctx, "alias-retirement-owner")
	require.NoError(t, err)
	newBook := func(title string) string {
		book, err := store.CreateBook(ctx, domain.Book{
			OwnerID: owner.ID, Title: title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
			LanguageTag: "de",
		})
		require.NoError(t, err)
		return book.ID
	}
	strongBook, calibreBook, coverBook := newBook("Strong bibliographic"), newBook("Calibre book"), newBook("Selected cover")
	connection := insertTestConnection(t, ctx, pool, owner.ID, "Cover catalog")

	_, err = pool.Exec(ctx, `
		INSERT INTO book_aliases(owner_id, book_id, alias_type, namespace, value) VALUES
			($1, $2, 'strong_bibliographic', 'isbn', '978-3-16-148410-0'),
			($1, $3, 'calibre_book', 'calibre_uuid', 'urn-uuid-one')`,
		owner.ID, strongBook, calibreBook)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO book_preparation_failures(owner_id, book_id, connection_id, entry_identifier, stage, code)
		VALUES ($1, $2, $3, 'entry-retained', 'fetch', 'source_download_failed')`, owner.ID, strongBook, connection.ID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO catalog_entry_covers(owner_id, connection_id, entry_identifier, state, advertised_at, media_type, width, height, content_hash, bytes)
		VALUES ($1, $2, 'entry-retained', 'available', now(), 'image/png', 4, 6, 'hash-retained', '\x696d616765')`, owner.ID, connection.ID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO book_covers(owner_id, book_id, selected_connection_id, selected_source_identifier)
		VALUES ($1, $2, $3, 'entry-retained')`, owner.ID, coverBook, connection.ID)
	require.NoError(t, err)
	// Migration 124 already ran, so it could not copy this selection: seed the
	// state it leaves, the Book's own copy in book_pushed_covers. Cover reads
	// use only that row now, and 125 must leave it in place.
	_, err = pool.Exec(ctx, `
		INSERT INTO book_pushed_covers(owner_id, book_id, media_type, width, height, content_hash, bytes)
		VALUES ($1, $2, 'image/png', 4, 6, 'hash-retained', '\x696d616765')`, owner.ID, coverBook)
	require.NoError(t, err)

	counts := func() (books, aliases, failures, covers, entryCovers, pushedCovers int) {
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM books WHERE owner_id = $1),
			       (SELECT count(*) FROM book_aliases WHERE owner_id = $1),
			       (SELECT count(*) FROM book_preparation_failures WHERE owner_id = $1),
			       (SELECT count(*) FROM book_covers WHERE owner_id = $1),
			       (SELECT count(*) FROM catalog_entry_covers WHERE owner_id = $1),
			       (SELECT count(*) FROM book_pushed_covers WHERE owner_id = $1)`, owner.ID).
			Scan(&books, &aliases, &failures, &covers, &entryCovers, &pushedCovers))
		return books, aliases, failures, covers, entryCovers, pushedCovers
	}
	booksBefore, aliasesBefore, failuresBefore, coversBefore, entryCoversBefore, pushedCoversBefore := counts()

	moveApplicationMigrationsTo(t, databaseURL, retireCatalogueEntryAliasesMigration)

	t.Run("both surviving alias kinds are kept", func(t *testing.T) {
		var strong, calibre int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE alias_type = 'strong_bibliographic'),
			       count(*) FILTER (WHERE alias_type = 'calibre_book')
			FROM book_aliases WHERE owner_id = $1`, owner.ID).Scan(&strong, &calibre))
		assert.Equal(t, 1, strong)
		assert.Equal(t, 1, calibre)
	})
	t.Run("connection_id is gone", func(t *testing.T) {
		var columns int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'book_aliases' AND column_name = 'connection_id'`).Scan(&columns))
		require.Zero(t, columns)
	})
	t.Run("the connection contract is gone", func(t *testing.T) {
		var contract bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'book_aliases_connection_contract')`).Scan(&contract))
		require.False(t, contract)
	})
	t.Run("the plain identity index rejects a duplicate tuple", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
			INSERT INTO book_aliases(owner_id, book_id, alias_type, namespace, value)
			VALUES ($1, $2, 'strong_bibliographic', 'isbn', '978-3-16-148410-0')`, owner.ID, calibreBook)
		require.Error(t, err, "a duplicate (owner_id, namespace, value) was accepted")
	})
	t.Run("the catalog-entry alias type is rejected", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
			INSERT INTO book_aliases(owner_id, book_id, alias_type, namespace, value)
			VALUES ($1, $2, 'catalog_entry', 'source_identifier', 'retired')`, owner.ID, strongBook)
		require.Error(t, err, "catalog_entry alias was accepted")
	})
	t.Run("every Book, alias, failure and cover row survives", func(t *testing.T) {
		books, aliases, failures, covers, entryCovers, pushedCovers := counts()
		assert.Equal(t, booksBefore, books)
		assert.Equal(t, aliasesBefore, aliases)
		assert.Equal(t, failuresBefore, failures)
		assert.Equal(t, coversBefore, covers)
		assert.Equal(t, entryCoversBefore, entryCovers)
		assert.Equal(t, pushedCoversBefore, pushedCovers)
		cover, err := store.GetBookCover(ctx, owner.ID, coverBook)
		require.NoError(t, err)
		assert.Equal(t, domain.BookCoverAvailable, cover.State)
		// This test builds before migration 127, when the per-Book table is
		// still book_pushed_covers; the store's resource query names the
		// renamed book_covers, so read the era's table directly.
		var bytes []byte
		require.NoError(t, pool.QueryRow(ctx, `SELECT bytes FROM book_pushed_covers
			WHERE owner_id = $1 AND book_id = $2`, owner.ID, coverBook).Scan(&bytes))
		assert.Equal(t, "image", string(bytes))
	})
}

// TestRetireCatalogueEntryAliasesMigrationRefusesAConnectionScopedAlias seeds
// the alias type the migration retires and proves the guard rolls everything
// back, leaving the schema and the rows exactly as they were.
func TestRetireCatalogueEntryAliasesMigrationRefusesAConnectionScopedAlias(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, retireCatalogueEntryAliasesMigration)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	defaultRetiredBookLanguageState(t, ctx, pool)

	owner, err := store.CreateUser(ctx, "alias-retirement-guard-owner")
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Still catalogued", MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageTag: "de",
	})
	require.NoError(t, err)
	connection := insertTestConnection(t, ctx, pool, owner.ID, "Retained catalog")
	_, err = pool.Exec(ctx, `
		INSERT INTO book_aliases(owner_id, book_id, connection_id, alias_type, namespace, value)
		VALUES ($1, $2, $3, 'catalog_entry', 'source_identifier', 'entry-retained')`, owner.ID, book.ID, connection.ID)
	require.NoError(t, err)

	var viewBefore string
	require.NoError(t, pool.QueryRow(ctx, `SELECT pg_get_viewdef('public.book_cover_states'::regclass)`).Scan(&viewBefore))

	err = migrateApplicationTo(databaseURL, retireCatalogueEntryAliasesMigration)
	require.Error(t, err, "the migration must refuse a remaining catalog-entry alias")

	t.Run("the alias and its column are unchanged", func(t *testing.T) {
		var aliases, columns int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM book_aliases WHERE owner_id = $1 AND alias_type = 'catalog_entry'),
			       (SELECT count(*) FROM information_schema.columns
			         WHERE table_schema = 'public' AND table_name = 'book_aliases' AND column_name = 'connection_id')`,
			owner.ID).Scan(&aliases, &columns))
		assert.Equal(t, 1, aliases)
		assert.Equal(t, 1, columns)
	})
	t.Run("the schema is unchanged", func(t *testing.T) {
		var contract bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'book_aliases_connection_contract')`).Scan(&contract))
		assert.True(t, contract)
		var viewAfter string
		require.NoError(t, pool.QueryRow(ctx, `SELECT pg_get_viewdef('public.book_cover_states'::regclass)`).Scan(&viewAfter))
		assert.Equal(t, viewBefore, viewAfter)
	})
}

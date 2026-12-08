//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The expand migration that creates the entry store, the data-only backfill,
// and the contract that drops the per-Book bytes (ADR 0038, ADR 0130).
const (
	catalogEntryCoversMigration  = 64
	catalogEntryCoverBackfill    = 65
	bookCoversContractMigration  = 66
	bookPushedCoversMigration    = 93
	bookCoverMigrationOwnerLabel = "cover-migration-owner"
)

// TestBookCoverBackfillCarriesExistingCoversThroughTheContract seeds per-Book
// covers in every state, runs the backfill and the contract, and proves each
// Book still resolves to what it showed before without any retrieval.
func TestBookCoverBackfillCarriesExistingCoversThroughTheContract(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error { return migrateApplicationTo(url, catalogEntryCoversMigration) })
	store := openIntegrationStore(t, ctx, databaseURL)
	defaultRetiredBookLanguageState(t, ctx, pool)
	owner, err := store.CreateUser(ctx, bookCoverMigrationOwnerLabel)
	require.NoError(t, err)
	connection := addFailureConnection(t, ctx, store, owner.ID, "Catalog")

	newBook := func(title string) string {
		book, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
		require.NoError(t, err)
		return book.ID
	}
	available, pending, unavailable, none := newBook("Available"), newBook("Pending"), newBook("Unavailable"), newBook("None")
	_, err = pool.Exec(ctx, `
		INSERT INTO book_covers(owner_id, book_id, state, selected_connection_id, selected_source_identifier, media_type, width, height, content_hash, bytes, advertised_at, fetched_at, failure_reason)
		VALUES ($1, $2, 'available', $5, 'entry-available', 'image/png', 4, 6, 'hash-available', '\x696d616765', now(), now(), NULL),
		       ($1, $3, 'pending', $5, 'entry-pending', NULL, NULL, NULL, NULL, NULL, now(), NULL, NULL),
		       ($1, $4, 'unavailable', $5, 'entry-unavailable', NULL, NULL, NULL, NULL, NULL, now(), NULL, 'fetch failed'),
		       ($1, $6, 'none', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL)`,
		owner.ID, available, pending, unavailable, connection.ID, none)
	require.NoError(t, err)

	moveApplicationMigrationsTo(t, databaseURL, catalogEntryCoverBackfill)
	countEntryRows := func() (rows, availableRows int) {
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE state = 'available') FROM catalog_entry_covers WHERE owner_id = $1`, owner.ID).Scan(&rows, &availableRows))
		return rows, availableRows
	}
	rows, availableRows := countEntryRows()
	assert.Equal(t, 3, rows, "one entry row per selected pair; a Book with no selection has none")
	assert.Equal(t, 1, availableRows)

	// The backfill is idempotent: running its statement again changes nothing.
	statement, err := migrations.FS.ReadFile("000065_catalog_entry_cover_backfill.up.sql")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(statement))
	require.NoError(t, err)
	rowsAgain, availableAgain := countEntryRows()
	assert.Equal(t, rows, rowsAgain)
	assert.Equal(t, availableRows, availableAgain)

	moveApplicationMigrationsTo(t, databaseURL, bookCoversContractMigration)
	// The store's cover queries also read the pushed-cover table (000093). This
	// test stops before migration 124, so it seeds the row that migration copies
	// the selected entry image into; the resource query never reads the
	// Catalog-entry selection.
	moveApplicationMigrationsTo(t, databaseURL, bookPushedCoversMigration)
	_, err = pool.Exec(ctx, `INSERT INTO book_pushed_covers(owner_id, book_id, media_type, width, height, content_hash, bytes)
		VALUES ($1, $2, 'image/png', 4, 6, 'hash-available', $3)`, owner.ID, available, []byte("image"))
	require.NoError(t, err)
	cover, err := store.GetBookCover(ctx, owner.ID, available)
	require.NoError(t, err)
	assert.Equal(t, domain.BookCoverAvailable, cover.State)
	assert.Equal(t, 4, cover.Width)
	// This test builds before migration 127, when the per-Book table is still
	// book_pushed_covers; the store's resource query names the renamed
	// book_covers, so read the era's table directly.
	var contentHash string
	var bytes []byte
	require.NoError(t, pool.QueryRow(ctx, `SELECT content_hash, bytes FROM book_pushed_covers
		WHERE owner_id = $1 AND book_id = $2`, owner.ID, available).Scan(&contentHash, &bytes))
	assert.Equal(t, "image", string(bytes))
	assert.Equal(t, "hash-available", contentHash)
	for book, want := range map[string]string{pending: domain.BookCoverPending, unavailable: domain.BookCoverUnavailable, none: domain.BookCoverNone} {
		cover, err := store.GetBookCover(ctx, owner.ID, book)
		require.NoError(t, err)
		assert.Equal(t, want, cover.State)
	}
	var selections int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM book_covers WHERE owner_id = $1`, owner.ID).Scan(&selections))
	assert.Equal(t, 3, selections, "the Book with no selection keeps no pointer row")
	var tableExists bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.book_cover_candidates') IS NOT NULL`).Scan(&tableExists))
	assert.False(t, tableExists)
}

// TestBookCoverContractRefusesToDropImagesWithNoSelectedEntry proves the
// contract does not silently lose an available image that has nowhere to move.
func TestBookCoverContractRefusesToDropImagesWithNoSelectedEntry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error { return migrateApplicationTo(url, catalogEntryCoversMigration) })
	store := openIntegrationStore(t, ctx, databaseURL)
	defaultRetiredBookLanguageState(t, ctx, pool)
	owner, err := store.CreateUser(ctx, bookCoverMigrationOwnerLabel)
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: "Orphan", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO book_covers(owner_id, book_id, state, media_type, width, height, content_hash, bytes)
		VALUES ($1, $2, 'available', 'image/png', 4, 6, 'hash', '\x696d616765')`, owner.ID, book.ID)
	require.NoError(t, err)

	moveApplicationMigrationsTo(t, databaseURL, catalogEntryCoverBackfill)
	err = migrateApplicationTo(databaseURL, bookCoversContractMigration)
	require.Error(t, err)
	var remaining int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM book_covers WHERE state = 'available'`).Scan(&remaining))
	assert.Equal(t, 1, remaining, "the failed contract changed nothing")
}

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

// preparationFailureCatalogIdentityMigration drops the Catalog connection and
// entry identity from Book preparation failures (ticket #3161).
const preparationFailureCatalogIdentityMigration = 126

// TestPreparationFailureCatalogIdentityDropKeepsStageAndCode builds a database
// before the drop with a stage/code-only EPUB failure, then proves the drop
// keeps the row and removes the two identity columns.
func TestPreparationFailureCatalogIdentityDropKeepsStageAndCode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, preparationFailureCatalogIdentityMigration)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "preparation-failure-drop-owner", false)
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Entry missing", MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState: domain.LanguageChosen, LanguageTag: "de",
	})
	require.NoError(t, err)
	require.NoError(t, store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
		OwnerID: owner.ID, BookID: book.ID,
		Stage: domain.BookPreparationStageEntry, Code: domain.BookPreparationCodeCatalogEntryMissing,
	}))

	moveApplicationMigrationsTo(t, databaseURL, preparationFailureCatalogIdentityMigration)

	var stage, code string
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT stage, code FROM book_preparation_failures
		WHERE owner_id = $1 AND book_id = $2`, owner.ID, book.ID).Scan(&stage, &code))
	assert.Equal(t, string(domain.BookPreparationStageEntry), stage)
	assert.Equal(t, string(domain.BookPreparationCodeCatalogEntryMissing), code)

	var columns int
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'book_preparation_failures'
		  AND column_name IN ('connection_id', 'entry_identifier')`).Scan(&columns))
	assert.Zero(t, columns, "the Catalog identity columns are gone")
}

// TestPreparationFailureCatalogIdentityDropRefusesRowsThatStillNameOne proves
// the guard: a failure that still names a connection raises and leaves the
// pre-migration row and columns unchanged.
func TestPreparationFailureCatalogIdentityDropRefusesRowsThatStillNameOne(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, preparationFailureCatalogIdentityMigration)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "preparation-failure-guard-owner", false)
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Still named", MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState: domain.LanguageChosen, LanguageTag: "de",
	})
	require.NoError(t, err)
	connection := insertTestConnection(t, ctx, pool, owner.ID, "Catalog")
	_, err = pool.Exec(ctx, `
		INSERT INTO book_preparation_failures(
			owner_id, book_id, connection_id, entry_identifier, stage, code)
		VALUES ($1, $2, $3, 'entry-1', 'fetch', 'source_download_failed')`,
		owner.ID, book.ID, connection.ID)
	require.NoError(t, err)

	err = migrateApplicationTo(databaseURL, preparationFailureCatalogIdentityMigration)
	require.Error(t, err, "the guard refuses to drop a named identity")

	var entryIdentifier string
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT COALESCE(entry_identifier, '') FROM book_preparation_failures
		WHERE owner_id = $1 AND book_id = $2`, owner.ID, book.ID).Scan(&entryIdentifier))
	assert.Equal(t, "entry-1", entryIdentifier, "the failed migration changed no row")

	var columns int
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'book_preparation_failures'
		  AND column_name IN ('connection_id', 'entry_identifier')`).Scan(&columns))
	assert.Equal(t, 2, columns, "the failed migration changed no column")
}

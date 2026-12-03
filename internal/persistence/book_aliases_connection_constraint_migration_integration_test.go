//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// connectionContractValidationMigration is the migration that validates
// book_aliases_connection_contract. The version before it is the schema the
// test seeds.
const connectionContractValidationMigration uint = 54

// TestBookAliasesConnectionContractMigrationValidatesExistingAliases exercises
// the forward-only validation over rows that predate it: the constraint is
// NOT VALID beforehand, both alias kinds are seeded, and migration 54 must
// leave the constraint validated. It builds before migration 125, which drops
// the retired catalog-entry alias type, and stops at 54, so it tests its own
// era and keeps passing after 125.
func TestBookAliasesConnectionContractMigrationValidatesExistingAliases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, retireCatalogueEntryAliasesMigration)
	})
	store := openIntegrationStore(t, ctx, databaseURL)

	require.True(t, bookAliasesConnectionContractValidated(ctx, t, pool),
		"a database before 125 must report the constraint validated")

	// Rewind to the migration that precedes the validation so the check runs
	// against an existing alias population instead of a freshly created schema.
	moveApplicationMigrationsTo(t, databaseURL, connectionContractValidationMigration-1)
	require.False(t, bookAliasesConnectionContractValidated(ctx, t, pool))

	owner, err := store.CreateUser(ctx, "alias-contract-owner", false)
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID:            owner.ID,
		Title:              "Catalog book",
		MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState:      domain.LanguageChosen,
		LanguageTag:        "de",
	})
	require.NoError(t, err)
	connection := insertTestConnection(t, ctx, pool, owner.ID, "Catalog")
	_, err = pool.Exec(ctx, `
INSERT INTO book_aliases(owner_id, book_id, connection_id, alias_type, namespace, value)
VALUES ($1, $2, $3, 'catalog_entry', 'source_identifier', 'catalog-entry-1')`, owner.ID, book.ID, connection.ID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
INSERT INTO book_aliases(owner_id, book_id, alias_type, namespace, value)
VALUES ($1, $2, 'strong_bibliographic', 'isbn', '978-3-16-148410-0')`, owner.ID, book.ID)
	require.NoError(t, err)

	moveApplicationMigrationsTo(t, databaseURL, connectionContractValidationMigration)

	assert.True(t, bookAliasesConnectionContractValidated(ctx, t, pool))
}

func bookAliasesConnectionContractValidated(ctx context.Context, t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	var validated bool
	err := pool.QueryRow(ctx,
		`SELECT convalidated FROM pg_constraint WHERE conname = 'book_aliases_connection_contract'`).Scan(&validated)
	require.NoError(t, err)
	return validated
}

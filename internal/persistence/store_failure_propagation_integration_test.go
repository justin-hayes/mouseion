//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestResolveOrCreateBookForAcquisitionPropagatesPersistenceFailures drops the
// identity tables one at a time so a lookup failure reaches the caller instead
// of being read as an absent match.
func TestResolveOrCreateBookForAcquisitionPropagatesPersistenceFailures(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	run := func(t *testing.T, statement string) error {
		t.Helper()
		url, _ := testutil.Postgres(t, ctx, Migrate)
		store := openIntegrationStore(t, ctx, url)
		owner, err := store.CreateUser(ctx, "acquisition-lookup-failure")
		require.NoError(t, err)
		book, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: "Selected", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
		require.NoError(t, err)
		_, err = store.Pool().Exec(ctx, statement)
		require.NoError(t, err)

		_, err = store.ResolveOrCreateBookForAcquisitionForBook(ctx, owner.ID, book.ID, "lookup-failure-source", "de", "Selected")
		return err
	}

	t.Run("the linked source lookup fails", func(t *testing.T) {
		err := run(t, `DROP TABLE source_materials CASCADE`)
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrNotFound)
		require.NotErrorIs(t, err, ErrSourceBookConflict)
		require.NotErrorIs(t, err, ErrAliasConflict)
	})

	t.Run("the alias lookup fails", func(t *testing.T) {
		err := run(t, `DROP TABLE book_aliases CASCADE`)
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrNotFound)
		require.NotErrorIs(t, err, ErrSourceBookConflict)
		require.NotErrorIs(t, err, ErrAliasConflict)
	})

	t.Run("the Book insert fails", func(t *testing.T) {
		url, _ := testutil.Postgres(t, ctx, Migrate)
		store := openIntegrationStore(t, ctx, url)
		owner, err := store.CreateUser(ctx, "acquisition-insert-failure")
		require.NoError(t, err)
		// A NOT VALID check constraint keeps every read working and rejects
		// only the create this path reaches.
		_, err = store.Pool().Exec(ctx, `ALTER TABLE books ADD CONSTRAINT acquisition_insert_failure CHECK (false) NOT VALID`)
		require.NoError(t, err)

		_, err = store.ResolveOrCreateBookForAcquisition(ctx, owner.ID, "insert-failure-source", "de", "Created")
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrNotFound)
	})
}

// addFailureConnection adds one named OPDS connection to an owner.
func addFailureConnection(t *testing.T, ctx context.Context, store *PostgresStore, owner, name string) testConnection {
	t.Helper()
	return insertTestConnection(t, ctx, store.Pool(), owner, name)
}

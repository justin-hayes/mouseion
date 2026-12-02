//go:build integration

package persistence

import (
	"context"
	"fmt"
	"strings"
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
		owner, err := store.CreateUser(ctx, "acquisition-lookup-failure", false)
		require.NoError(t, err)
		book, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: "Selected", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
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

	t.Run("the unscoped alias lookup fails", func(t *testing.T) {
		err := run(t, `DROP TABLE book_aliases CASCADE`)
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrNotFound)
		require.NotErrorIs(t, err, ErrSourceBookConflict)
		require.NotErrorIs(t, err, ErrAliasConflict)
	})
}

// raiseOnWrite installs a trigger that raises for one write statement, so a
// failure reaches the caller instead of being read as a successful write.
func raiseOnWrite(t *testing.T, ctx context.Context, store *PostgresStore, table, event, when string) {
	t.Helper()
	name := "test_raise_" + table + "_" + strings.ReplaceAll(event, " ", "")
	statement := fmt.Sprintf(`
CREATE FUNCTION %[1]s() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'forced %[1]s'; END; $$;
CREATE TRIGGER %[1]s BEFORE %[2]s ON %[3]s FOR EACH ROW %[4]s EXECUTE FUNCTION %[1]s()`, name, event, table, when)
	_, err := store.Pool().Exec(ctx, statement)
	require.NoError(t, err)
}

// addFailureConnection adds one named OPDS connection to an owner.
func addFailureConnection(t *testing.T, ctx context.Context, store *PostgresStore, owner, name string) testConnection {
	t.Helper()
	return insertTestConnection(t, ctx, store.Pool(), owner, name)
}

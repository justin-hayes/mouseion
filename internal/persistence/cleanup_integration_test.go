//go:build integration

package persistence

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

func openIntegrationStore(t *testing.T, ctx context.Context, databaseURL string) *PostgresStore {
	t.Helper()
	return openIntegrationStoreWithObjectStore(t, ctx, databaseURL, testutil.Garage(t, ctx).Store(t))
}

// openIntegrationStoreWithObjectStore attaches the given bucket, so a test can
// observe or break the stored objects directly.
func openIntegrationStoreWithObjectStore(t *testing.T, ctx context.Context, databaseURL string, objects objectstore.Store) *PostgresStore {
	t.Helper()
	store, err := Open(ctx, databaseURL, WithObjectStore(objects))
	require.NoError(t, err)
	testutil.Cleanup(t, "persistence store", store.Close)
	return store
}

func rollbackIntegrationTx(t *testing.T, ctx context.Context, tx pgx.Tx) {
	t.Helper()
	if err := tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		t.Errorf("rollback transaction: %v", err)
	}
}

// cleanupIntegrationTx registers a checked rollback that runs even when an
// early require fails. tx is passed by value so a later reassignment of the
// caller's variable cannot change which transaction is rolled back.
func cleanupIntegrationTx(t *testing.T, tx pgx.Tx) {
	t.Helper()
	t.Cleanup(func() { rollbackIntegrationTx(t, context.Background(), tx) })
}

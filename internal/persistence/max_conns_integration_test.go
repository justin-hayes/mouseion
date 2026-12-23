//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/testutil"
)

// TestWithMaxConnsCapsThePool proves the option caps the pool Open returns.
func TestWithMaxConnsCapsThePool(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store, err := Open(ctx, databaseURL, WithMaxConns(37))
	require.NoError(t, err)
	testutil.Cleanup(t, "persistence store", store.Close)

	require.Equal(t, int32(37), store.Pool().Config().MaxConns)
}

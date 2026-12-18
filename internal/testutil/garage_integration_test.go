//go:build integration

package testutil

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/stretchr/testify/require"
)

func TestGarageStoresAreIsolated(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	config := Garage(t, ctx)
	first := config.Store(t)
	second := config.Store(t)

	require.NoError(t, first.Put(ctx, "same-key", []byte("first")))
	_, err := second.Head(ctx, "same-key")
	require.ErrorIs(t, err, objectstore.ErrNotFound)
	require.NoError(t, second.Put(ctx, "same-key", []byte("second")))
	got, err := first.Get(ctx, "same-key")
	require.NoError(t, err)
	require.Equal(t, []byte("first"), got)
}

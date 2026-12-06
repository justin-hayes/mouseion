//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/reqtiming"
	"github.com/justin-hayes/mouseion/internal/testutil"
)

// TestQueryTracerCountsOnlyInstrumentedContexts proves the tracer Open installs
// records queries issued under a request-timing context, by sqlc name, and
// ignores those issued without one.
func TestQueryTracerCountsOnlyInstrumentedContexts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store, err := Open(ctx, databaseURL, WithRequestTiming())
	require.NoError(t, err)
	testutil.Cleanup(t, "persistence store", store.Close)

	timedCtx, rec := reqtiming.NewContext(ctx)
	_, err = store.Pool().Exec(timedCtx, "-- name: TimedOne :exec\nSELECT 1")
	require.NoError(t, err)
	_, err = store.Pool().Exec(timedCtx, "SELECT   2")
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, "SELECT 3")
	require.NoError(t, err)

	queries := rec.Queries()
	t.Run("only the instrumented context is counted", func(t *testing.T) {
		t.Parallel()
		require.Len(t, queries, 2)
	})
	t.Run("a sqlc comment names the query", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "TimedOne", queries[0].Name)
	})
	t.Run("hand-written SQL is named by a collapsed prefix", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "SELECT 2", queries[1].Name)
	})
	t.Run("a query records its rows and duration", func(t *testing.T) {
		t.Parallel()
		require.EqualValues(t, 1, queries[0].Rows)
		require.Positive(t, queries[0].Duration)
	})
}

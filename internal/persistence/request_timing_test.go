package persistence

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/reqtiming"
)

func TestRequestTimingTracer(t *testing.T) {
	t.Parallel()
	var tr requestTimingTracer
	ctx, rec := reqtiming.NewContext(context.Background())
	started := tr.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{SQL: "-- name: Foo :one\nSELECT 1"})
	failed := tr.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{SQL: "SELECT 2"})
	// The second query finishes first.
	tr.TraceQueryEnd(failed, nil, pgx.TraceQueryEndData{Err: context.Canceled})
	tr.TraceQueryEnd(started, nil, pgx.TraceQueryEndData{CommandTag: pgconn.NewCommandTag("SELECT 4")})
	bare := context.Background()
	tr.TraceQueryEnd(tr.TraceQueryStart(bare, nil, pgx.TraceQueryStartData{SQL: "SELECT 3"}), nil, pgx.TraceQueryEndData{})
	qs := rec.Queries()

	t.Run("a context without a recorder is excluded", func(t *testing.T) {
		t.Parallel()
		require.Len(t, qs, 2)
	})
	t.Run("a query is named from its sqlc comment", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "Foo", qs[0].Name)
	})
	t.Run("queries are ordered by start, not finish", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "SELECT 2", qs[1].Name)
	})
	t.Run("a successful query records its rows", func(t *testing.T) {
		t.Parallel()
		require.EqualValues(t, 4, qs[0].Rows)
	})
	t.Run("a failed query records no rows", func(t *testing.T) {
		t.Parallel()
		require.EqualValues(t, -1, qs[1].Rows)
	})
}

func TestRowCount(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		tag  string
		want int64
	}{
		{"INSERT 0 5", 5},
		{"UPDATE 3", 3},
		{"DELETE 2", 2},
		{"SELECT 7", 7},
		{"MERGE 4", 4},
		{"COPY 6", 6},
		{"FETCH 1", 1},
		{"MOVE 8", 8},
		{"BEGIN", -1},
		{"COMMIT", -1},
		{"SET", -1},
	} {
		t.Run(tc.tag, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, rowCount(pgx.TraceQueryEndData{CommandTag: pgconn.NewCommandTag(tc.tag)}))
		})
	}
}

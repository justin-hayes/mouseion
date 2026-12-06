package persistence

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/reqtiming"
)

func TestRequestTimingTracerRecordsOnlyInstrumentedContexts(t *testing.T) {
	t.Parallel()
	var tr requestTimingTracer
	ctx, rec := reqtiming.NewContext(context.Background())
	started := tr.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{SQL: "-- name: Foo :one\nSELECT 1"})
	tr.TraceQueryEnd(started, nil, pgx.TraceQueryEndData{CommandTag: pgconn.NewCommandTag("SELECT 4")})
	failed := tr.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{SQL: "SELECT 2"})
	tr.TraceQueryEnd(failed, nil, pgx.TraceQueryEndData{Err: context.Canceled})

	bare := context.Background()
	tr.TraceQueryEnd(tr.TraceQueryStart(bare, nil, pgx.TraceQueryStartData{SQL: "SELECT 3"}), nil, pgx.TraceQueryEndData{})

	qs := rec.Queries()
	require.Len(t, qs, 2)
	require.Equal(t, "Foo", qs[0].Name)
	require.EqualValues(t, 4, qs[0].Rows)
	require.EqualValues(t, -1, qs[1].Rows)
}

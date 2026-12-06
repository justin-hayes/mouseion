package persistence

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/justin-hayes/mouseion/internal/reqtiming"
)

// requestTimingTracer is a pgx.QueryTracer that adds each query to the Recorder in its
// context. The application issues no batches or COPY, so no other tracer
// interface is needed.
type requestTimingTracer struct{}

var _ pgx.QueryTracer = requestTimingTracer{}

type startKey struct{}

type queryStart struct {
	rec   *reqtiming.Recorder
	name  string
	began time.Time
}

// WithRequestTiming installs a query tracer that adds each query issued under
// a reqtiming context to that request's Recorder, and ignores the rest.
func WithRequestTiming() OpenOption {
	return func(cfg *pgxpool.Config) { cfg.ConnConfig.Tracer = requestTimingTracer{} }
}

// TraceQueryStart notes the query's name and start when ctx has a Recorder.
func (requestTimingTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	rec := reqtiming.FromContext(ctx)
	if rec == nil {
		return ctx
	}
	return context.WithValue(ctx, startKey{}, &queryStart{rec: rec, name: reqtiming.QueryName(data.SQL), began: time.Now()})
}

// TraceQueryEnd records the finished query.
func (requestTimingTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	start, ok := ctx.Value(startKey{}).(*queryStart)
	if !ok {
		return
	}
	rows := int64(-1)
	if data.Err == nil {
		rows = data.CommandTag.RowsAffected()
	}
	start.rec.Add(reqtiming.Query{Name: start.name, Duration: time.Since(start.began), Rows: rows})
}

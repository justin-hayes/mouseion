package persistence

import (
	"context"
	"strings"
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
	seq   int64
	name  string
	began time.Time
}

// WithRequestTiming installs a query tracer that adds each query issued under
// a reqtiming context to that request's Recorder, and ignores the rest.
func WithRequestTiming() OpenOption {
	return OpenOption{apply: func(cfg *pgxpool.Config) { cfg.ConnConfig.Tracer = requestTimingTracer{} }}
}

// TraceQueryStart notes the query's name and start when ctx has a Recorder.
func (requestTimingTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	rec := reqtiming.FromContext(ctx)
	if rec == nil {
		return ctx
	}
	return context.WithValue(ctx, startKey{}, &queryStart{rec: rec, seq: rec.Begin(), name: reqtiming.QueryName(data.SQL), began: time.Now()}) //nolint:forbidigo // elapsed-time measurement; time.Since reads the monotonic clock.
}

// TraceQueryEnd records the finished query.
func (requestTimingTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	start, ok := ctx.Value(startKey{}).(*queryStart)
	if !ok {
		return
	}
	start.rec.Add(reqtiming.Query{Seq: start.seq, Rows: rowCount(data), Name: start.name, Duration: time.Since(start.began)})
}

// rowCount is the rows a finished command reports, or -1 when it failed or
// its tag carries no count (BEGIN, COMMIT, SET).
func rowCount(data pgx.TraceQueryEndData) int64 {
	if data.Err != nil {
		return -1
	}
	verb, _, _ := strings.Cut(data.CommandTag.String(), " ")
	switch verb {
	case "INSERT", "UPDATE", "DELETE", "SELECT", "MERGE", "COPY", "FETCH", "MOVE":
		return data.CommandTag.RowsAffected()
	default:
		return -1
	}
}

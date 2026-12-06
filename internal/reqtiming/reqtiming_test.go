package reqtiming

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestParseMode(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]Mode{"": Off, "off": Off, "SUMMARY": Summary, "queries": Queries} {
		got, err := ParseMode(in)
		require.NoError(t, err, in)
		require.Equal(t, want, got, in)
	}
	_, err := ParseMode("verbose")
	require.ErrorContains(t, err, EnvVar)
}

func TestQueryName(t *testing.T) {
	t.Parallel()
	require.Equal(t, "ListStudyProgress", QueryName("-- name: ListStudyProgress :many\nSELECT 1"))
	require.Equal(t, "X", QueryName("\n  -- name: X :exec\nDELETE"))
	require.Equal(t, "UPDATE t SET a = $1", QueryName("UPDATE  t\n\tSET a = $1"))
	long := QueryName("SELECT " + strings.Repeat("column, ", 20) + "x FROM t")
	require.True(t, strings.HasSuffix(long, "…"))
	require.LessOrEqual(t, len(long), fallbackLen+len("…"))
}

func TestRecorderIsConcurrencySafe(t *testing.T) {
	t.Parallel()
	ctx, rec := NewContext(context.Background())
	require.Same(t, rec, FromContext(ctx))
	require.Nil(t, FromContext(context.Background()))
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() { FromContext(ctx).Add(Query{Name: "Q", Duration: time.Millisecond}) })
	}
	wg.Wait()
	require.Len(t, rec.Queries(), 50)
}

func TestSummaryFormatting(t *testing.T) {
	t.Parallel()
	require.Equal(t, "db=0.0ms queries=0", (&Recorder{}).Summary())
	rec := &Recorder{}
	rec.Add(Query{Name: "A", Duration: 120 * time.Millisecond})
	rec.Add(Query{Name: "B", Duration: 95 * time.Millisecond})
	rec.Add(Query{Name: "C", Duration: 2500 * time.Microsecond})
	rec.Add(Query{Name: "A", Duration: 30 * time.Millisecond})
	rec.Add(Query{Name: "D", Duration: 40 * time.Millisecond})
	require.Equal(t, "db=288ms queries=5 slowest=A:120ms,B:95ms,D:40ms repeats=A x2:150ms", rec.Summary())
}

func TestMiddlewareLogsStatusAndFiltersQuery(t *testing.T) {
	t.Parallel()
	var lines []string
	logf := func(format string, args ...any) { lines = append(lines, sprintf(format, args...)) }
	h := Middleware(Queries, logf, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		FromContext(r.Context()).Add(Query{Name: "Q", Duration: time.Millisecond, Rows: 3})
		w.WriteHeader(http.StatusTeapot)
	}))
	req := newRequest(http.MethodGet, "/de/study?answer=reveal&run=2&token=secret&x=1")
	req.Header.Set("Cookie", "session=secret")
	h.ServeHTTP(httptest.NewRecorder(), req)
	require.Len(t, lines, 2)
	require.Contains(t, lines[0], "request GET /de/study?answer=reveal&run=2 status=418 total=")
	require.NotContains(t, lines[0], "secret")
	require.Contains(t, lines[0], "queries=1")
	require.Equal(t, "mouseion:   query 1 Q 1.0ms rows=3", lines[1])
}

func TestMiddlewareSummaryModeDefaultsStatusAndSkipsStatic(t *testing.T) {
	t.Parallel()
	var lines []string
	logf := func(format string, args ...any) { lines = append(lines, sprintf(format, args...)) }
	h := Middleware(Summary, logf, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("ok"))
		if err != nil {
			return
		}
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}))
	h.ServeHTTP(httptest.NewRecorder(), newRequest(http.MethodPost, "/x"))
	h.ServeHTTP(httptest.NewRecorder(), newRequest(http.MethodGet, "/static/app.css"))
	require.Len(t, lines, 1)
	require.Contains(t, lines[0], "request POST /x status=200")
}

func TestMiddlewareOffReturnsHandlerUnchanged(t *testing.T) {
	t.Parallel()
	called, instrumented := false, false
	inner := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		called, instrumented = true, FromContext(r.Context()) != nil
	})
	h := Middleware(Off, nil, inner)
	h.ServeHTTP(httptest.NewRecorder(), newRequest(http.MethodGet, "/"))
	require.True(t, called)
	require.False(t, instrumented)
}

func sprintf(format string, args ...any) string { return fmt.Sprintf(format, args...) }

func newRequest(method, target string) *http.Request {
	return httptest.NewRequestWithContext(context.Background(), method, target, nil)
}

func TestMiddlewareIgnoresInterimStatus(t *testing.T) {
	t.Parallel()
	var lines []string
	logf := func(format string, args ...any) { lines = append(lines, sprintf(format, args...)) }
	h := Middleware(Summary, logf, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusEarlyHints)
		w.WriteHeader(http.StatusNotFound)
	}))
	h.ServeHTTP(httptest.NewRecorder(), newRequest(http.MethodGet, "/x"))
	require.Contains(t, lines[0], "status=404")
}

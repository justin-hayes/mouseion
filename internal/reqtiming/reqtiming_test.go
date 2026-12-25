package reqtiming

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestParseMode(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		input string
		want  Mode
	}{
		{"empty means off", "", Off},
		{"blank means off", "  \t", Off},
		{"off", "off", Off},
		{"summary is case-insensitive", "SUMMARY", Summary},
		{"queries ignores surrounding whitespace", " queries ", Queries},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseMode(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
	t.Run("an unknown value names the variable", func(t *testing.T) {
		t.Parallel()
		_, err := ParseMode("verbose")
		require.ErrorContains(t, err, EnvVar)
	})
}

func TestQueryName(t *testing.T) {
	t.Parallel()
	t.Run("takes the sqlc name", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "ListStudyProgress", QueryName("-- name: ListStudyProgress :many\nSELECT 1"))
	})
	t.Run("skips leading whitespace before the sqlc name", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "X", QueryName("\n  -- name: X :exec\nDELETE"))
	})
	t.Run("collapses whitespace in the fallback", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "UPDATE t SET a = $1", QueryName("UPDATE  t\n\tSET a = $1"))
	})
	t.Run("truncates a long fallback", func(t *testing.T) {
		t.Parallel()
		long := QueryName("SELECT " + strings.Repeat("column, ", 20) + "x FROM t")
		require.True(t, strings.HasSuffix(long, "…"))
		require.LessOrEqual(t, len(long), fallbackLen+len("…"))
	})
}

func TestRecorder(t *testing.T) {
	t.Parallel()
	t.Run("the context carries the recorder", func(t *testing.T) {
		t.Parallel()
		ctx, rec := NewContext(context.Background())
		require.Same(t, rec, FromContext(ctx))
	})
	t.Run("a bare context has no recorder", func(t *testing.T) {
		t.Parallel()
		require.Nil(t, FromContext(context.Background()))
	})
	t.Run("concurrent adds are all kept", func(t *testing.T) {
		t.Parallel()
		ctx, rec := NewContext(context.Background())
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() { FromContext(ctx).Add(Query{Name: "Q", Duration: time.Millisecond}) })
		}
		wg.Wait()
		require.Len(t, rec.Queries(), 50)
	})
	t.Run("queries come back in the order they started", func(t *testing.T) {
		t.Parallel()
		rec := &Recorder{}
		first, second := rec.Begin(), rec.Begin()
		rec.Add(Query{Seq: second, Name: "Second"})
		rec.Add(Query{Seq: first, Name: "First"})
		qs := rec.Queries()
		require.Equal(t, "First", qs[0].Name)
		require.Equal(t, "Second", qs[1].Name)
	})
	t.Run("each recorder has its own id", func(t *testing.T) {
		t.Parallel()
		_, a := NewContext(context.Background())
		_, b := NewContext(context.Background())
		require.Len(t, a.ID, 8)
		require.NotEqual(t, a.ID, b.ID)
	})
}

func TestSummaryFormatting(t *testing.T) {
	t.Parallel()
	t.Run("an empty recorder reports no queries", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "db=0.0ms queries=0", (&Recorder{}).Summary())
	})
	t.Run("totals, slowest three and repeats", func(t *testing.T) {
		t.Parallel()
		rec := &Recorder{}
		rec.Add(Query{Name: "A", Duration: 120 * time.Millisecond})
		rec.Add(Query{Name: "B", Duration: 95 * time.Millisecond})
		rec.Add(Query{Name: "C", Duration: 2500 * time.Microsecond})
		rec.Add(Query{Name: "A", Duration: 30 * time.Millisecond})
		rec.Add(Query{Name: "D", Duration: 40 * time.Millisecond})
		require.Equal(t, "db=288ms queries=5 slowest=A:120ms,B:95ms,D:40ms repeats=A x2:150ms", rec.Summary())
	})
}

// serve runs one request through Middleware and returns the lines it logged.
func serve(t *testing.T, mode Mode, handler http.HandlerFunc, requests ...*http.Request) []string {
	t.Helper()
	var lines []string
	logf := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	h := Middleware(mode, logf, handler)
	for _, req := range requests {
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	return lines
}

func writeBody(w http.ResponseWriter) {
	if _, err := w.Write([]byte("ok")); err != nil {
		return
	}
}

func flush(w http.ResponseWriter) {
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func newRequest(method, target string) *http.Request {
	return httptest.NewRequestWithContext(context.Background(), method, target, nil)
}

func TestMiddlewareLogsStatusAndFiltersQuery(t *testing.T) {
	t.Parallel()
	req := newRequest(http.MethodGet, "/de/study?answer=reveal&run=2&token=secret&x=1")
	req.Header.Set("Cookie", "session=secret")
	lines := serve(t, Queries, func(w http.ResponseWriter, r *http.Request) {
		rec := FromContext(r.Context())
		rec.Add(Query{Seq: rec.Begin(), Name: "Q", Duration: time.Millisecond, Rows: 3})
		w.WriteHeader(http.StatusTeapot)
	}, req)
	require.Len(t, lines, 2)
	id := strings.Fields(strings.SplitN(lines[0], "id=", 2)[1])[0]

	t.Run("the summary keeps only the answer and run parameters", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, lines[0], "request GET /de/study?answer=reveal&run=2 id=")
	})
	t.Run("the secret query parameter and cookie are not logged", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, strings.Join(lines, "\n"), "secret")
	})
	t.Run("the status is captured", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, lines[0], " status=418 total=")
	})
	t.Run("the summary counts the queries", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, lines[0], "queries=1")
	})
	t.Run("a query detail line carries the request id and rows", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "mouseion:   query 1 id="+id+" Q 1.0ms rows=3", lines[1])
	})
}

func TestMiddlewareQueryLines(t *testing.T) {
	t.Parallel()
	lines := serve(t, Queries, func(_ http.ResponseWriter, r *http.Request) {
		rec := FromContext(r.Context())
		first, second := rec.Begin(), rec.Begin()
		rec.Add(Query{Seq: second, Name: "Second", Duration: time.Millisecond, Rows: 1})
		rec.Add(Query{Seq: first, Name: "BEGIN", Duration: time.Millisecond, Rows: -1})
	}, newRequest(http.MethodGet, "/x"))
	require.Len(t, lines, 3)
	t.Run("queries are listed in the order they started", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, lines[1], "query 1 ")
		require.Contains(t, lines[1], " BEGIN ")
		require.Contains(t, lines[2], " Second ")
	})
	t.Run("rows are left out when the command reports none", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, lines[1], "rows=")
		require.Contains(t, lines[2], " rows=1")
	})
}

func TestMiddlewareSummaryMode(t *testing.T) {
	t.Parallel()
	lines := serve(t, Summary, func(w http.ResponseWriter, _ *http.Request) {
		writeBody(w)
		flush(w)
	}, newRequest(http.MethodPost, "/x"), newRequest(http.MethodGet, "/static/app.css"))
	t.Run("the status defaults to 200", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, lines[0], "request POST /x id=")
		require.Contains(t, lines[0], " status=200")
	})
	t.Run("static requests are skipped", func(t *testing.T) {
		t.Parallel()
		require.Len(t, lines, 1)
	})
}

func TestMiddlewareSkipsHealthEndpoints(t *testing.T) {
	t.Parallel()
	called := map[string]bool{}
	instrumented := map[string]bool{}
	lines := serve(t, Summary, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			called[r.URL.Path] = true
			instrumented[r.URL.Path] = FromContext(r.Context()) != nil
		}
		writeBody(w)
	},
		newRequest(http.MethodGet, "/healthz"),
		newRequest(http.MethodGet, "/readyz"),
		newRequest(http.MethodGet, "/healthz/extra"),
		newRequest(http.MethodGet, "/readyz/extra"),
		newRequest(http.MethodGet, "/de/study"),
	)
	t.Run("health endpoints log nothing and other paths still log", func(t *testing.T) {
		t.Parallel()
		require.Len(t, lines, 3)
		require.Contains(t, lines[0], "request GET /healthz/extra id=")
		require.Contains(t, lines[1], "request GET /readyz/extra id=")
		require.Contains(t, lines[2], "request GET /de/study id=")
	})
	t.Run("both health handlers still run without a recorder", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name string
			path string
		}{
			{name: "healthz", path: "/healthz"},
			{name: "readyz", path: "/readyz"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				require.True(t, called[tc.path], tc.path)
				require.False(t, instrumented[tc.path], tc.path)
			})
		}
	})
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

func TestMiddlewareStatusCapture(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		want    string
	}{
		{"an interim status is ignored", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			w.WriteHeader(http.StatusNotFound)
		}, "status=404"},
		{"a later WriteHeader after Flush keeps 200", func(w http.ResponseWriter, _ *http.Request) {
			flush(w)
			w.WriteHeader(http.StatusInternalServerError)
		}, "status=200"},
		{"a later WriteHeader after Write keeps 200", func(w http.ResponseWriter, _ *http.Request) {
			writeBody(w)
			w.WriteHeader(http.StatusInternalServerError)
		}, "status=200"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			lines := serve(t, Summary, tc.handler, newRequest(http.MethodGet, "/x"))
			require.Len(t, lines, 1)
			require.Contains(t, lines[0], tc.want)
		})
	}
	t.Run("ResponseController reaches the underlying writer", func(t *testing.T) {
		t.Parallel()
		var flushErr error
		serve(t, Summary, func(w http.ResponseWriter, _ *http.Request) {
			flushErr = http.NewResponseController(w).Flush()
		}, newRequest(http.MethodGet, "/x"))
		require.NoError(t, flushErr)
	})
}

func TestStatusWriterUnwrap(t *testing.T) {
	t.Parallel()
	inner := httptest.NewRecorder()
	require.Same(t, inner, (&statusWriter{ResponseWriter: inner}).Unwrap())
}

func TestSummaryRepeats(t *testing.T) {
	t.Parallel()
	rec := &Recorder{}
	for _, name := range []string{"A", "A", "B", "B", "C", "C", "D", "D"} {
		rec.Add(Query{Name: name, Duration: time.Millisecond})
	}
	require.Equal(t, "db=8.0ms queries=8 slowest=A:1.0ms,A:1.0ms,B:1.0ms repeats=A x2:2.0ms,B x2:2.0ms,C x2:2.0ms", rec.Summary())
}

func TestMiddlewareLogsThroughStandardLogByDefault(t *testing.T) {
	var buf strings.Builder
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	h := Middleware(Summary, nil, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	h.ServeHTTP(httptest.NewRecorder(), newRequest(http.MethodGet, "/x"))
	require.Contains(t, buf.String(), "mouseion: request GET /x")
}

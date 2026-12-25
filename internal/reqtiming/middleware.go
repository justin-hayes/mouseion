package reqtiming

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// keptParams are the only query-string parameters logged: they change what
// Study does.
var keptParams = []string{"answer", "run"}

// Middleware times every request outside /static/, /healthz and /readyz and
// logs it through logf (log.Printf when nil). Off returns next unchanged.
func Middleware(mode Mode, logf func(format string, args ...any), next http.Handler) http.Handler {
	if mode == Off {
		return next
	}
	if logf == nil {
		logf = log.Printf
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" || strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		ctx, rec := NewContext(r.Context())
		sw := &statusWriter{ResponseWriter: w}
		began := time.Now() //nolint:forbidigo // elapsed-time measurement; time.Since reads the monotonic clock.
		defer func() {
			logf("mouseion: request %s %s id=%s status=%d total=%s %s", r.Method, loggedPath(r.URL), rec.ID, sw.status(), FormatDuration(time.Since(began)), rec.Summary())
			if mode != Queries {
				return
			}
			for i, q := range rec.Queries() {
				line := fmt.Sprintf("mouseion:   query %d id=%s %s %s", i+1, rec.ID, q.Name, FormatDuration(q.Duration))
				if q.Rows >= 0 {
					line += fmt.Sprintf(" rows=%d", q.Rows)
				}
				logf("%s", line)
			}
		}()
		next.ServeHTTP(sw, r.WithContext(ctx))
	})
}

func loggedPath(u *url.URL) string {
	p := u.EscapedPath()
	kept := url.Values{}
	query := u.Query()
	for _, k := range keptParams {
		if v, ok := query[k]; ok {
			kept[k] = v
		}
	}
	if len(kept) > 0 {
		p += "?" + kept.Encode()
	}
	return p
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) status() int {
	if w.code == 0 {
		return http.StatusOK
	}
	return w.code
}

func (w *statusWriter) WriteHeader(code int) {
	// 1xx responses are interim; the final status follows (101 is final).
	if w.code == 0 && (code >= http.StatusOK || code == http.StatusSwitchingProtocols) {
		w.code = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	w.commit()
	return w.ResponseWriter.Write(b)
}

// commit records the implicit 200 a Write or Flush sends, so a later
// WriteHeader, which net/http ignores, cannot change the logged status.
func (w *statusWriter) commit() {
	if w.code == 0 {
		w.code = http.StatusOK
	}
}

// Flush keeps streaming responses working.
func (w *statusWriter) Flush() {
	w.commit()
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer (Hijack,
// deadlines).
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

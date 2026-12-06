// Package reqtiming is opt-in, per-request timing and database query
// instrumentation. A middleware gives every request a Recorder in its context;
// a pgx query tracer adds each query issued under that context to it; the
// middleware logs one summary line (and, in queries mode, one line per query)
// when the handler returns. Queries issued without a Recorder in their context
// (River workers, startup) are ignored. Query arguments are never recorded.
package reqtiming

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Mode selects how much is logged.
type Mode int

const (
	// Off installs nothing.
	Off Mode = iota
	// Summary logs one line per HTTP request.
	Summary
	// Queries logs the summary line plus one line per query.
	Queries
)

// EnvVar is the environment variable that selects the Mode.
const EnvVar = "MOUSEION_REQUEST_TIMING"

// ParseMode reads the value of EnvVar: empty or "off", "summary", or "queries".
func ParseMode(value string) (Mode, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "off":
		return Off, nil
	case "summary":
		return Summary, nil
	case "queries":
		return Queries, nil
	default:
		return Off, fmt.Errorf("%s must be off, summary or queries, got %q", EnvVar, value)
	}
}

// Query is one finished database query.
type Query struct {
	// Seq is the order the query started in, from Recorder.Begin.
	Seq      int64
	Name     string
	Duration time.Duration
	// Rows is the rows affected or returned, as pgx reports it; -1 when the
	// command reports no row count (BEGIN, COMMIT, SET) or failed.
	Rows int64
}

type recorderKey struct{}

// Recorder accumulates the queries of one request. It is safe for concurrent
// use.
type Recorder struct {
	// ID is a short random identifier that tells concurrent requests' log
	// lines apart.
	ID      string
	mu      sync.Mutex
	seq     int64
	queries []Query
}

func newID() string {
	var b [4]byte
	_, _ = rand.Read(b[:]) // never fails in Go 1.24+
	return hex.EncodeToString(b[:])
}

// NewContext returns ctx carrying a new Recorder, and that Recorder.
func NewContext(ctx context.Context) (context.Context, *Recorder) {
	r := &Recorder{ID: newID()}
	return context.WithValue(ctx, recorderKey{}, r), r
}

// FromContext returns the Recorder in ctx, or nil.
func FromContext(ctx context.Context) *Recorder {
	if r, ok := ctx.Value(recorderKey{}).(*Recorder); ok {
		return r
	}
	return nil
}

// Begin returns the next sequence number; call it when a query starts and
// carry it to Add in Query.Seq.
func (r *Recorder) Begin() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	return r.seq
}

// Add records one query.
func (r *Recorder) Add(q Query) {
	r.mu.Lock()
	r.queries = append(r.queries, q)
	r.mu.Unlock()
}

// Queries returns a copy of the recorded queries in the order they started.
func (r *Recorder) Queries() []Query {
	r.mu.Lock()
	qs := append([]Query(nil), r.queries...)
	r.mu.Unlock()
	sort.SliceStable(qs, func(i, j int) bool { return qs[i].Seq < qs[j].Seq })
	return qs
}

const (
	slowestShown = 3
	repeatsShown = 3
	fallbackLen  = 48
)

// QueryName names a query from the "-- name: X :kind" comment sqlc puts first
// in its SQL, or, for hand-written SQL, a short whitespace-collapsed prefix.
func QueryName(sql string) string {
	s := strings.TrimLeft(sql, " \t\r\n")
	if rest, ok := strings.CutPrefix(s, "-- name:"); ok {
		if fields := strings.Fields(rest); len(fields) > 0 {
			return fields[0]
		}
	}
	collapsed := strings.Join(strings.Fields(s), " ")
	if len(collapsed) > fallbackLen {
		collapsed = collapsed[:fallbackLen] + "…"
	}
	return collapsed
}

// FormatDuration prints sub-10ms durations with a decimal, since a Study
// render's cost is many small queries.
func FormatDuration(d time.Duration) string {
	ms := float64(d) / float64(time.Millisecond)
	if ms >= 10 {
		return fmt.Sprintf("%.0fms", ms)
	}
	return fmt.Sprintf("%.1fms", ms)
}

// Summary renders the db part of the summary line: total database time, query
// count, the slowest queries, and the names issued more than once with their
// count and combined time.
func (r *Recorder) Summary() string {
	qs := r.Queries()
	var total time.Duration
	for _, q := range qs {
		total += q.Duration
	}
	out := fmt.Sprintf("db=%s queries=%d", FormatDuration(total), len(qs))
	if len(qs) == 0 {
		return out
	}
	out += " slowest=" + slowestQueries(qs)
	if repeats := repeatedQueries(qs); repeats != "" {
		out += " repeats=" + repeats
	}
	return out
}

func slowestQueries(qs []Query) string {
	slow := qs // a snapshot from Queries, so sorting it in place is safe
	sort.SliceStable(slow, func(i, j int) bool { return slow[i].Duration > slow[j].Duration })
	if len(slow) > slowestShown {
		slow = slow[:slowestShown]
	}
	parts := make([]string, 0, len(slow))
	for _, q := range slow {
		parts = append(parts, q.Name+":"+FormatDuration(q.Duration))
	}
	return strings.Join(parts, ",")
}

type repeat struct {
	name  string
	count int
	total time.Duration
}

// repeatedQueries lists the names issued more than once, by combined time.
func repeatedQueries(qs []Query) string {
	byName := map[string]*repeat{}
	for _, q := range qs {
		agg := byName[q.Name]
		if agg == nil {
			agg = &repeat{name: q.Name}
			byName[q.Name] = agg
		}
		agg.count++
		agg.total += q.Duration
	}
	repeats := make([]*repeat, 0, len(byName))
	for _, agg := range byName {
		if agg.count > 1 {
			repeats = append(repeats, agg)
		}
	}
	sort.Slice(repeats, func(i, j int) bool {
		if repeats[i].total != repeats[j].total {
			return repeats[i].total > repeats[j].total
		}
		return repeats[i].name < repeats[j].name
	})
	if len(repeats) > repeatsShown {
		repeats = repeats[:repeatsShown]
	}
	parts := make([]string, 0, len(repeats))
	for _, rp := range repeats {
		parts = append(parts, fmt.Sprintf("%s x%d:%s", rp.name, rp.count, FormatDuration(rp.total)))
	}
	return strings.Join(parts, ",")
}

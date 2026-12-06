//go:build integration

package testutil

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// SeedBookReadSpan links a fresh Document digest to a Book, records one Read
// span over the unit's half-open offsets, and places it in the Book's current
// analysis. It is how a test gives a Book the counting Read span Read text and
// Encounters need.
func SeedBookReadSpan(t *testing.T, ctx context.Context, pool *pgxpool.Pool, ownerID, deviceID, bookID, runID, corpusID, unitID string, start, end int64, startedAt time.Time) {
	t.Helper()
	digest := fmt.Sprintf("readspan%032x", time.Now().UnixNano())
	_, err := pool.Exec(ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'confirmed')`, ownerID, digest, bookID)
	require.NoError(t, err)
	var spanID string
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
VALUES ($1, $2, $3, '/body/DocFragment[1]/body/p[1]/text().0', '/body/DocFragment[1]/body/p[1]/text().0', $4, 30)
RETURNING id::text`, ownerID, digest, deviceID, startedAt).Scan(&spanID))
	_, err = pool.Exec(ctx, `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
VALUES ($1, $2, $3, $4, $5, $6, 'exact', 'exact')`, spanID, runID, corpusID, unitID, start, end)
	require.NoError(t, err)
}

//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// readSpansSetup is an analysed Book whose digest is linked, with Read spans
// seeded straight into the placements table.
type readSpansSetup struct {
	*resolutionSetup
	corpusID string
	unitID   string
	spans    int
}

func newReadSpansSetup(t *testing.T) *readSpansSetup {
	t.Helper()
	s := newResolutionSetup(t)
	s.link(t)
	var corpusID, unitID string
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `
SELECT ca.corpus_id::text, u.unit_id
  FROM current_analysis_identity ca
  JOIN source_material_units u ON u.owner_id = ca.owner_id AND u.source_material_id = ca.source_material_id AND u.snapshot_id = ca.snapshot_id
 WHERE ca.owner_id = $1 AND ca.book_id = $2
 ORDER BY u.unit_order
 LIMIT 1`, s.alice.ID, s.book.ID).Scan(&corpusID, &unitID))
	return &readSpansSetup{resolutionSetup: s, corpusID: corpusID, unitID: unitID}
}

// span stores one Read span of the Book's linked digest.
func (s *readSpansSetup) span(t *testing.T) string {
	t.Helper()
	s.spans++
	start := fmt.Sprintf("/body/DocFragment[2]/body/p[%d]/text().0", s.spans)
	var id string
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
VALUES ($1, $2, $3, $4, $4, now(), 30)
RETURNING id::text`, s.alice.ID, lookupsDigest, s.aliceDevice, start).Scan(&id))
	return id
}

// place records a placement against the current analysis, or an unplaced row
// with its reason.
func (s *readSpansSetup) place(t *testing.T, spanID string, reason domain.ReadSpanUnplacedReason) {
	t.Helper()
	pool := s.store.Pool()
	switch reason {
	case "":
		_, err := pool.Exec(t.Context(), `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
VALUES ($1, $2, $3, $4, 0, 1, 'exact', 'exact')`, spanID, s.runID, s.corpusID, s.unitID)
		require.NoError(t, err)
	case domain.ReadSpanAnotherFile:
		_, err := pool.Exec(t.Context(), `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, reason)
VALUES ($1, $2, $3)`, spanID, s.runID, reason)
		require.NoError(t, err)
	default:
		_, err := pool.Exec(t.Context(), `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, reason)
VALUES ($1, $2, $3, $4, $5)`, spanID, s.runID, s.corpusID, s.unitID, reason)
		require.NoError(t, err)
	}
}

func (s *readSpansSetup) detail(t *testing.T) string {
	t.Helper()
	response := getAs(t, s.h, bookDetailURL(s.book.ID), s.aliceCookies)
	require.Equal(t, http.StatusOK, response.Code)
	return response.Body.String()
}

func TestBookDetailReadSpansLineIsAbsentWhenEverySpanIsPlaced(t *testing.T) {
	s := newReadSpansSetup(t)
	s.place(t, s.span(t), "")

	detail := s.detail(t)

	assert.NotContains(t, detail, `id="book-detail-read-spans"`)
	assert.NotContains(t, detail, "data-read-spans-unplaced")
}

func TestBookDetailReadSpansLineCountsCurrentRunReasonsAndIgnoresPendingSpans(t *testing.T) {
	s := newReadSpansSetup(t)
	for range 8 {
		s.place(t, s.span(t), domain.ReadSpanAnotherFile)
	}
	for range 4 {
		s.place(t, s.span(t), domain.ReadSpanTooCoarse)
	}
	s.span(t) // no placement: still waiting, so it counts nothing
	// A placement from another analysis run is stale, so it counts nothing too.
	var otherRun string
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `
SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id = $1 AND book_id <> $2 LIMIT 1`, s.alice.ID, s.book.ID).Scan(&otherRun))
	stale := s.span(t)
	_, err := s.store.Pool().Exec(t.Context(), `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, reason)
VALUES ($1, $2, $3, $4, $5)`, stale, otherRun, s.corpusID, s.unitID, domain.ReadSpanTooCoarse)
	require.NoError(t, err)

	detail := s.detail(t)

	assert.Contains(t, detail, `id="book-detail-read-spans"`)
	assert.Contains(t, detail, "12 reading stretches")
	assert.Contains(t, detail, "another file (8), position too coarse (4)")
	assert.NotContains(t, detail, "position too coarse (5)", "the stale placement is pending and counts nothing")
}

func TestBookDetailReadSpansLineCountsPiecesOutsideTheAnalysedText(t *testing.T) {
	s := newReadSpansSetup(t)
	// A screen that crosses into a unit the analysis leaves out: one piece is
	// placed and the span names the unit it could not place, as the placement
	// job stores it.
	span := s.span(t)
	s.place(t, span, "")
	_, err := s.store.Pool().Exec(t.Context(), `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, reason)
VALUES ($1, $2, $3, $4, $5)`, span, s.runID, s.corpusID, s.unitID, domain.ReadSpanOutsideAnalysedText)
	require.NoError(t, err)

	detail := s.detail(t)

	assert.Contains(t, detail, `id="book-detail-read-spans"`)
	assert.Contains(t, detail, "1 reading stretch")
	assert.Contains(t, detail, "outside the analysed text (1)")
}

func TestBookDetailReadSpansLineUsesTheSingularForOneSpan(t *testing.T) {
	s := newReadSpansSetup(t)
	s.place(t, s.span(t), domain.ReadSpanAnotherFile)

	detail := s.detail(t)

	assert.Contains(t, detail, "1 reading stretch")
	assert.Contains(t, detail, "another file (1)")
}

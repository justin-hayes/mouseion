//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/persistence"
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
	return s.spanIn(t, 2)
}

// spanIn stores one Read span of the Book's linked digest at the given spine
// item, counted from 1 as KOReader's DocFragment does.
func (s *readSpansSetup) spanIn(t *testing.T, fragment int) string {
	t.Helper()
	s.spans++
	start := fmt.Sprintf("/body/DocFragment[%d]/body/p[%d]/text().0", fragment, s.spans)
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
		return
	case domain.ReadSpanAnotherFile:
		_, err := pool.Exec(t.Context(), `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, reason)
VALUES ($1, $2, $3)`, spanID, s.runID, reason)
		require.NoError(t, err)
		return
	case domain.ReadSpanClassicalFile, domain.ReadSpanNoAnalysis,
		domain.ReadSpanOutsideAnalysedText, domain.ReadSpanTooCoarse,
		domain.ReadSpanEndsOutOfOrder:
	}
	_, err := pool.Exec(t.Context(), `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, reason)
VALUES ($1, $2, $3, $4, $5)`, spanID, s.runID, s.corpusID, s.unitID, reason)
	require.NoError(t, err)
}

func (s *readSpansSetup) detail(t *testing.T) string {
	t.Helper()
	response := getAs(t, s.h, bookDetailURL(s.book.ID), s.aliceCookies)
	require.Equal(t, http.StatusOK, response.Code)
	return response.Body.String()
}

func TestBookDetailReadSpansLineIsAbsentWhenEverySpanIsPlaced(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	s.place(t, s.span(t), "")

	detail := s.detail(t)

	t.Run("shows no Read spans section", func(t *testing.T) {
		require.NotContains(t, detail, `id="book-detail-read-spans"`)
	})
	t.Run("shows no unplaced count", func(t *testing.T) {
		require.NotContains(t, detail, "data-read-spans-unplaced")
	})
}

func TestBookDetailReadSpansLineCountsCurrentRunReasonsAndIgnoresPendingSpans(t *testing.T) {
	t.Parallel()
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

	t.Run("shows the Read spans section", func(t *testing.T) {
		require.Contains(t, detail, `id="book-detail-read-spans"`)
	})
	t.Run("counts the current run's reasons", func(t *testing.T) {
		require.Contains(t, detail, "12 reading stretches")
		require.Contains(t, detail, "another file (8), position too coarse (4)")
	})
	t.Run("ignores a stale placement", func(t *testing.T) {
		require.NotContains(t, detail, "position too coarse (5)", "the stale placement is pending and counts nothing")
	})
}

// locateReadSpanEndForTest is persistence's Read span placer over the epub
// locator, which the production placement worker passes too.
func locateReadSpanEndForTest(data []byte, spineIndex uint64, xpointer string, contract int, matched domain.MatchedConvention, unitText string) (int, domain.PositionPrecision, error) {
	location, err := epub.LocatePosition(data, spineIndex, xpointer, contract, matched, unitText)
	return location.Offset, location.Precision, err
}

func TestBookDetailReadSpansLineCountsTheCurrentRunAfterAReanalysis(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	s.place(t, s.spanIn(t, 1), domain.ReadSpanTooCoarse)
	require.Contains(t, s.detail(t), "position too coarse (1)")

	// Replace the Book's analysis: the span it counted now waits for placement
	// again, and what the earlier run recorded is not read as current.
	newRun := s.reanalyse(t)
	t.Run("a reanalysis does not show the earlier run's reasons", func(t *testing.T) {
		require.NotContains(t, s.detail(t), `id="book-detail-read-spans"`)
		require.NotContains(t, s.detail(t), "position too coarse (1)")
	})

	require.NoError(t, persistence.ResolveBookReadSpansWithPlanning(t.Context(), s.store.Pool(), s.alice.ID, s.book.ID, false, false, persistence.ReadSpanPlacementLocators{Place: locateReadSpanEndForTest}, nil))

	t.Run("the placement is made again against the new run", func(t *testing.T) {
		require.Contains(t, s.detail(t), "position too coarse (1)")
		var run string
		require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT analysis_run_id::text FROM read_span_placements`).Scan(&run))
		require.Equal(t, newRun, run)
	})
}

// reanalyse completes a second run over the Book's content and publishes it,
// returning its id.
func (s *readSpansSetup) reanalyse(t *testing.T) string {
	t.Helper()
	pool := s.store.Pool()
	var newRun, newCorpus string
	require.NoError(t, pool.QueryRow(t.Context(), `
INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at)
SELECT owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,'2','second','completed',now()
  FROM analysis_runs WHERE owner_id=$1 AND id=$2 RETURNING id::text`, s.alice.ID, s.runID).Scan(&newRun))
	require.NoError(t, pool.QueryRow(t.Context(), `
INSERT INTO corpora(owner_id,source_material_id,artifact_hash,status,analysis_run_id)
SELECT owner_id,source_material_id,artifact_hash,'complete',$2::uuid
  FROM corpora WHERE owner_id=$1 AND id=$3 RETURNING id::text`, s.alice.ID, newRun, s.corpusID).Scan(&newCorpus))
	_, err := pool.Exec(t.Context(), `UPDATE analysis_runs SET corpus_id=$3 WHERE owner_id=$1 AND id=$2`, s.alice.ID, newRun, newCorpus)
	require.NoError(t, err)
	_, err = pool.Exec(t.Context(), `UPDATE book_current_analyses SET analysis_run_id=$3 WHERE owner_id=$1 AND book_id=$2`, s.alice.ID, s.book.ID, newRun)
	require.NoError(t, err)
	return newRun
}

func TestBookDetailReadSpansLineDoesNotCountAPartlyPlacedSpan(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	// A screen that crosses into a unit the analysis leaves out: one piece is
	// placed and the span names the unit it could not place, as the placement
	// job stores it. A span with a placed piece is not unplaced.
	span := s.span(t)
	s.place(t, span, "")
	_, err := s.store.Pool().Exec(t.Context(), `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, reason)
VALUES ($1, $2, $3, $4, $5)`, span, s.runID, s.corpusID, s.unitID, domain.ReadSpanOutsideAnalysedText)
	require.NoError(t, err)

	detail := s.detail(t)

	t.Run("shows no Read spans section", func(t *testing.T) {
		require.NotContains(t, detail, `id="book-detail-read-spans"`)
	})
	t.Run("shows no unplaced count", func(t *testing.T) {
		require.NotContains(t, detail, "data-read-spans-unplaced")
	})
}

func TestBookDetailReadSpansLineCountsASpanWhollyOutsideTheAnalysedText(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	s.place(t, s.span(t), domain.ReadSpanOutsideAnalysedText)

	detail := s.detail(t)

	t.Run("shows the Read spans section", func(t *testing.T) {
		require.Contains(t, detail, `id="book-detail-read-spans"`)
	})
	t.Run("counts the span", func(t *testing.T) {
		require.Contains(t, detail, "1 reading stretch")
		require.Contains(t, detail, "outside the analysed text (1)")
	})
}

func TestBookDetailReadSpansLineShowsNoAnalysisYetWhenTheBookHasNone(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	span := s.span(t)
	_, err := s.store.Pool().Exec(t.Context(), `
INSERT INTO read_span_placements (read_span_id, reason) VALUES ($1, $2)`, span, domain.ReadSpanNoAnalysis)
	require.NoError(t, err)
	_, err = s.store.Pool().Exec(t.Context(), `DELETE FROM book_current_analyses WHERE owner_id = $1 AND book_id = $2`, s.alice.ID, s.book.ID)
	require.NoError(t, err)

	detail := s.detail(t)

	t.Run("shows the Read spans section", func(t *testing.T) {
		require.Contains(t, detail, `id="book-detail-read-spans"`)
	})
	t.Run("names the missing analysis", func(t *testing.T) {
		require.Contains(t, detail, "1 reading stretch")
		require.Contains(t, detail, "no analysis yet (1)")
	})
}

func TestBookDetailReadSpansLineUsesTheSingularForOneSpan(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	s.place(t, s.span(t), domain.ReadSpanAnotherFile)

	detail := s.detail(t)

	t.Run("uses the singular", func(t *testing.T) {
		require.Contains(t, detail, "1 reading stretch")
	})
	t.Run("names the reason", func(t *testing.T) {
		require.Contains(t, detail, "another file (1)")
	})
}

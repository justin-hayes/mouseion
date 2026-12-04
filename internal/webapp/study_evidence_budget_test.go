//go:build integration && budget

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// seedEvidenceScale seeds a Book's read history at a realistic volume: many
// placed Read spans and many resolved Lookups of the same language. The fixture
// has no Device to replay against Postgres, so the facts are written directly.
func (s *studyHarness) seedEvidenceScale(book domain.Book, device string) {
	s.t.Helper()
	corpusID, unitID := analysisUnit(s.t, s.store, s.owner.ID, book.ID)
	var runID string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT analysis_run_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, s.owner.ID, book.ID).Scan(&runID))
	var end int64
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT COALESCE(max(end_offset)+1, 1) FROM corpus_sentences
 WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 AND unit_id=$4`, s.owner.ID, runID, corpusID, unitID).Scan(&end))
	const (
		digest = "evid_scale_bulk"
		count  = 100
	)
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO document_links (owner_id, document_digest, book_id, how)
VALUES ($1, $2, $3, 'confirmed')
ON CONFLICT (owner_id, document_digest) DO UPDATE SET book_id = EXCLUDED.book_id`, s.owner.ID, digest, book.ID)
	require.NoError(s.t, err)
	start := s.clock.Now().Add(-7 * 24 * time.Hour)
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
SELECT $1, $2, $3, '/body/p[' || g || ']/text().0', '/body/p[' || g || ']/text().40',
       $4::timestamptz + (g * 15 || ' minutes')::interval, 30
  FROM generate_series(1, $5::int) g`, s.owner.ID, digest, device, start, count)
	require.NoError(s.t, err)
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
SELECT id, $1, $2, $3, 0, $4, 'exact', 'exact'
  FROM read_spans
 WHERE owner_id=$5 AND document_digest=$6`, runID, corpusID, unitID, end, s.owner.ID, digest)
	require.NoError(s.t, err)

	var sentence, token, tokenStart, tokenEnd int64
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT t.sentence_ordinal, t.token_ordinal, t.start_offset, t.end_offset
  FROM corpus_tokens t
  JOIN current_analysis_identity cai ON cai.owner_id = t.owner_id AND cai.analysis_run_id = t.analysis_run_id
   AND cai.corpus_id = t.corpus_id AND cai.book_id = $2
 WHERE t.owner_id=$1 AND t.canonical_lemma='haus'
 ORDER BY t.sentence_ordinal, t.token_ordinal
 LIMIT 1`, s.owner.ID, book.ID).Scan(&sentence, &token, &tokenStart, &tokenEnd))
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO lookups (owner_id, document_digest, device_id, word, selection, looked_up_at)
SELECT $1, $2, $3, 'haus' || g, 'haus', $4::timestamptz + (g * 15 || ' minutes')::interval
  FROM generate_series(1, $5::int) g`, s.owner.ID, digest, device, start, count)
	require.NoError(s.t, err)
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO lookup_resolutions (lookup_id, analysis_run_id, unit_id, span_start, span_end, sentence_ordinal, token_ordinal)
SELECT l.id, $1, $2, $3, $4, $5, $6
  FROM lookups l
 WHERE l.owner_id=$7 AND l.document_digest=$8`, runID, unitID, tokenStart, tokenEnd, sentence, token, s.owner.ID, digest)
	require.NoError(s.t, err)
}

// TestStudyEvidencePageStaysFastOnTheScaleLibrary checks the language-wide
// derived read against a Book with hundreds of placed Read spans and resolved
// Lookups, on the scale library.
//
//nolint:paralleltest // it holds page requests to wall-clock budgets, which concurrent tests would distort.
func TestStudyEvidencePageStaysFastOnTheScaleLibrary(t *testing.T) {
	s := newStudyHarness(t)
	book := s.seedBook("evidence-scale", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	s.prepareStudyBooks()
	device := s.encounterDevice()
	s.seedEvidenceScale(book, device)
	s.inflateLibrary(studyScaleIdentities)
	s.settle()
	s.within("the Study evidence page", func() int {
		return getAs(t, s.h, "/de/study/evidence", s.cookies).Code
	}, http.StatusOK)
}

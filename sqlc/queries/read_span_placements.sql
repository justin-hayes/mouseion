-- Read span placements (#3096, spec #3091, ADR 0152): where each Read span sits
-- in the linked Book's current analysis, and why one could not be placed. Every
-- query is scoped to the owner.

-- name: ListBookReadSpansToPlace :many
-- The Book's Read spans that are pending (the read_spans_to_place view): none
-- yet, a placement from an earlier analysis, or one waiting for a link or an
-- analysis that may have arrived.
SELECT s.id::text AS id, s.document_digest::text AS document_digest, s.start_xpointer, s.end_xpointer
  FROM read_spans_to_place p
  JOIN read_spans s ON s.id = p.read_span_id
 WHERE p.owner_id = sqlc.arg('owner')::uuid AND p.book_id = sqlc.arg('book')::uuid
 ORDER BY s.started_at, s.id;

-- name: CountBookReadSpansToPlace :one
-- How many of the Book's Read spans are pending, when the latest arrived, and
-- the analysis run they would be placed against: the revision a write queues
-- the Book's placement under.
SELECT count(*)::bigint AS pending, COALESCE(max(p.received_at), 'epoch')::timestamptz AS latest,
       COALESCE(max(p.current_run_id::text), '')::text AS analysis_run
  FROM read_spans_to_place p
 WHERE p.owner_id = sqlc.arg('owner')::uuid AND p.book_id = sqlc.arg('book')::uuid;

-- name: ListBooksWithReadSpansToPlace :many
-- Every Book with Read spans awaiting placement, for the catch-up at startup.
SELECT p.owner_id::text AS owner_id, p.book_id::text AS book_id, count(*)::bigint AS pending,
       max(p.received_at)::timestamptz AS latest, COALESCE(max(p.current_run_id::text), '')::text AS analysis_run
  FROM read_spans_to_place p
 GROUP BY p.owner_id, p.book_id
 ORDER BY p.owner_id, p.book_id;

-- name: ClearReadSpanPlacements :exec
-- Removes a span's placements, so a placement pass stores exactly what it
-- places and a span that is no longer placed keeps no stale piece.
DELETE FROM read_span_placements p
 USING read_spans s
 WHERE p.read_span_id = s.id AND p.read_span_id = sqlc.arg('span')::uuid AND s.owner_id = sqlc.arg('owner')::uuid;

-- name: PutReadSpanPlacement :exec
-- Stores one placement or unplaced row for the owner's Read span. A placed row
-- names the analysis run, corpus, unit, offsets and each end's precision; an
-- unplaced row names its reason. The caller clears the span's earlier rows.
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision, reason)
SELECT s.id, sqlc.narg('analysis_run')::uuid, sqlc.narg('corpus')::uuid, sqlc.narg('unit')::text,
       sqlc.narg('span_start')::bigint, sqlc.narg('span_end')::bigint,
       sqlc.narg('start_precision')::text, sqlc.narg('end_precision')::text, sqlc.narg('reason')::text
  FROM read_spans s
 WHERE s.id = sqlc.arg('span')::uuid AND s.owner_id = sqlc.arg('owner')::uuid;

-- name: BookReadSpans :many
-- How many of the Book's linked Read spans have no placed piece in its current
-- analysis, by reason, and how many wait for an analysis when it has none. A
-- span with at least one placed piece in the current run is not counted, even
-- when it also has a reason; one wholly outside the analysed text is.
SELECT p.reason, count(*)::bigint AS count
  FROM read_span_placements p
  JOIN read_spans s ON s.id = p.read_span_id
  JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest
  LEFT JOIN current_analysis_identity ca ON ca.owner_id = k.owner_id AND ca.book_id = k.book_id
 WHERE k.owner_id = sqlc.arg('owner')::uuid AND k.book_id = sqlc.arg('book')::uuid
   AND p.reason IS NOT NULL
   AND (
       (ca.analysis_run_id IS NULL AND p.reason = 'no_analysis')
       OR (p.analysis_run_id = ca.analysis_run_id
           AND NOT EXISTS (
               SELECT 1 FROM read_span_placements placed
                WHERE placed.read_span_id = p.read_span_id
                  AND placed.reason IS NULL
                  AND placed.analysis_run_id = ca.analysis_run_id)))
 GROUP BY p.reason
 ORDER BY p.reason;

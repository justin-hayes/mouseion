-- Read span placements (#3096, spec #3091, ADR 0152): where each Read span sits
-- in the linked Book's current analysis, and why one could not be placed. Every
-- query is scoped to the owner.

-- name: ListBookReadSpansToPlace :many
-- The Book's Read spans the placement job places: the pending ones (the
-- read_spans_to_place view): none yet, a placement from an earlier analysis, or
-- one waiting for a link or an analysis that may have arrived; on the
-- ship-time catch-up, every span of the Book's current generated Library file,
-- which is placed inside its spine file's slice of the unit (#3395); and, on the
-- one-time refusal catch-up, every span refused as too_coarse in the current
-- analysis, which the empty-element rule may place now (#3840). The generated
-- file's spans must be re-placed once because a placement recorded under the
-- whole-unit rule that shipped before slicing cannot be told from a sliced one
-- once stored (#3417 catch-up). The refused spans are recorded again when the
-- new rule still refuses them. An ordinary job leaves all three groups alone,
-- so it never re-walks a Book's whole history. Placing an unchanged span stores
-- the same result.
SELECT s.id::text AS id, s.document_digest::text AS document_digest, s.start_xpointer, s.end_xpointer
  FROM read_spans s
  JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest
  LEFT JOIN read_spans_to_place p ON p.owner_id = s.owner_id AND p.read_span_id = s.id
  LEFT JOIN current_analysis_identity cai
    ON cai.owner_id = k.owner_id AND cai.book_id = k.book_id
  LEFT JOIN library_files lf
    ON lf.owner_id = cai.owner_id AND lf.book_id = cai.book_id
   AND lf.state = 'current' AND lf.provenance = 'generated'
   AND lf.content_revision_id = cai.content_revision_id
   AND lf.document_digest = s.document_digest
  LEFT JOIN read_span_placements refused
    ON refused.read_span_id = s.id
   AND refused.reason = 'too_coarse'
   AND refused.analysis_run_id = cai.analysis_run_id
 WHERE k.owner_id = sqlc.arg('owner')::uuid AND k.book_id = sqlc.arg('book')::uuid
   AND (p.read_span_id IS NOT NULL
        OR (sqlc.arg('catch_up')::boolean AND lf.id IS NOT NULL)
        OR (sqlc.arg('retry_too_coarse')::boolean AND refused.id IS NOT NULL))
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
-- The Books with a Read span the placement job places: the pending ones (the
-- read_spans_to_place view), and every Book with a Read span of its current
-- generated Library file, which is placed inside its spine file's slice (#3395)
-- and so is placed again at each start, like the generation sweep. It reports
-- how many spans there are and when the latest arrived: a revision that changes
-- when another span arrives or the Book's analysis changes.
SELECT k.owner_id::text AS owner_id, k.book_id::text AS book_id,
       count(DISTINCT s.id)::bigint AS pending, max(s.received_at)::timestamptz AS latest,
       COALESCE(max(cai.analysis_run_id::text), '')::text AS analysis_run
  FROM read_spans s
  JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest
  LEFT JOIN read_spans_to_place p ON p.owner_id = s.owner_id AND p.read_span_id = s.id
  LEFT JOIN current_analysis_identity cai
    ON cai.owner_id = k.owner_id AND cai.book_id = k.book_id
  LEFT JOIN library_files lf
    ON lf.owner_id = cai.owner_id AND lf.book_id = cai.book_id
   AND lf.state = 'current' AND lf.provenance = 'generated'
   AND lf.content_revision_id = cai.content_revision_id
   AND lf.document_digest = s.document_digest
 WHERE p.read_span_id IS NOT NULL OR lf.id IS NOT NULL
 GROUP BY k.owner_id, k.book_id
 ORDER BY k.owner_id, k.book_id;

-- name: ListBooksWithRefusedReadSpans :many
-- The Books with a Read span refused as too_coarse in its current analysis, for
-- the one-time catch-up the empty-element rule needs (#3840). It reports how
-- many spans were refused and when the latest arrived, the revision a placement
-- job keys on.
SELECT k.owner_id::text AS owner_id, k.book_id::text AS book_id,
       count(DISTINCT s.id)::bigint AS pending, max(s.received_at)::timestamptz AS latest,
       COALESCE(max(cai.analysis_run_id::text), '')::text AS analysis_run
  FROM read_spans s
  JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest
  JOIN current_analysis_identity cai
    ON cai.owner_id = k.owner_id AND cai.book_id = k.book_id
  JOIN read_span_placements refused
    ON refused.read_span_id = s.id
   AND refused.reason = 'too_coarse'
   AND refused.analysis_run_id = cai.analysis_run_id
 GROUP BY k.owner_id, k.book_id
 ORDER BY k.owner_id, k.book_id;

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

-- name: BookOlderCopyDevices :many
-- Devices reading an older copy of the Book (spec #4295): each Device whose
-- latest report linked to the Book came after the Book's current pushed Library
-- file became current under a Document digest the Book's current content
-- revision does not accept. Reports are the Book's Position reports (any
-- source) and its linked Read spans. Each row gives the Device's name, its
-- latest report time and how many of its Read spans from that report's digest
-- are unplaced as another file in the current analysis (0 without a current
-- analysis). A Device's latest report is its newest by time; on an equal time
-- an accepted digest beats an unaccepted one, then the higher Document digest.
-- A Book with no current pushed Library file or a generated one names no
-- Device; revoked Devices are listed like others.
WITH current AS (
  SELECT lf.owner_id, lf.book_id, lf.content_revision_id,
         COALESCE(lf.became_current_at, lf.received_at) AS became_current_at
    FROM library_files lf
   WHERE lf.owner_id = sqlc.arg('owner')::uuid
     AND lf.book_id = sqlc.arg('book')::uuid
     AND lf.state = 'current'
     AND lf.provenance = 'pushed'
),
raw_report AS (
  SELECT c.owner_id, c.book_id, c.content_revision_id,
         r.device_id, r.document_digest, r.recorded_at AS reported_at
    FROM current c
    JOIN reading_position_reports r ON r.owner_id = c.owner_id AND r.book_id = c.book_id
  UNION ALL
  SELECT c.owner_id, c.book_id, c.content_revision_id,
         s.device_id, s.document_digest, s.received_at AS reported_at
    FROM current c
    JOIN read_spans s ON s.owner_id = c.owner_id
),
report AS (
  SELECT r.device_id, r.document_digest, r.reported_at,
         EXISTS (
           SELECT 1 FROM source_content_revision_document_digests d
            WHERE d.owner_id = r.owner_id
              AND d.revision_id = r.content_revision_id
              AND d.document_digest = r.document_digest
         ) AS accepted
    FROM raw_report r
    JOIN document_links k
      ON k.owner_id = r.owner_id AND k.document_digest = r.document_digest AND k.book_id = r.book_id
),
latest AS (
  SELECT DISTINCT ON (device_id)
         device_id, document_digest, reported_at, accepted
    FROM report
   ORDER BY device_id, reported_at DESC, accepted DESC, document_digest DESC
),
another AS (
  SELECT s.device_id, s.document_digest, count(*)::bigint AS unplaced
    FROM current c
    JOIN current_analysis_identity ca ON ca.owner_id = c.owner_id AND ca.book_id = c.book_id
    JOIN read_span_placements p ON p.analysis_run_id = ca.analysis_run_id AND p.reason = 'another_file'
    JOIN read_spans s ON s.id = p.read_span_id AND s.owner_id = c.owner_id
    JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest AND k.book_id = c.book_id
   WHERE NOT EXISTS (
           SELECT 1 FROM read_span_placements placed
            WHERE placed.read_span_id = p.read_span_id
              AND placed.reason IS NULL
              AND placed.analysis_run_id = ca.analysis_run_id)
   GROUP BY s.device_id, s.document_digest
)
SELECT dv.id::text AS device_id,
       dv.name::text AS device_name,
       l.reported_at::timestamptz AS last_report_at,
       COALESCE(a.unplaced, 0)::bigint AS unplaced_read_spans
  FROM latest l
  JOIN current c ON l.reported_at > c.became_current_at
  JOIN devices dv ON dv.owner_id = c.owner_id AND dv.id = l.device_id
  LEFT JOIN another a ON a.device_id = l.device_id AND a.document_digest = l.document_digest
 WHERE NOT l.accepted
 ORDER BY l.reported_at DESC, dv.id;

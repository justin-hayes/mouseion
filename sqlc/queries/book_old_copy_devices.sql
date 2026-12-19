-- Book detail's old-copy Device notice (spec #4295). Every read is
-- owner-scoped.

-- name: BookOldCopyDevices :many
-- The Devices reading an older copy of the Book: a Device whose latest report
-- linked to the Book is newer than the moment the current Library file became
-- current and is under a Document digest the current content revision does not
-- accept. Counted reports are progress sync pushes and Read spans, the newest
-- of either being the Device's latest report. A Device whose latest report is
-- the current revision's accepted digest is not named. A Book with no current
-- analysis, no current Library file, or a generated classical Library file
-- names no Device. Each row gives the Device's name, the last report time of
-- its unaccepted digest, and how many of its Read spans are unplaced as
-- another file in the current analysis.
WITH current AS (
  SELECT ca.owner_id, ca.book_id, ca.analysis_run_id, ca.content_revision_id,
         COALESCE(lf.became_current_at, lf.received_at)::timestamptz AS became_current_at
    FROM current_analysis_identity ca
    JOIN library_files lf
      ON lf.owner_id = ca.owner_id AND lf.book_id = ca.book_id
     AND lf.state = 'current' AND lf.provenance <> 'generated'
   WHERE ca.owner_id = sqlc.arg('owner')::uuid AND ca.book_id = sqlc.arg('book')::uuid
),
report AS (
  SELECT r.device_id, r.document_digest, r.recorded_at AS reported_at,
         EXISTS (
           SELECT 1 FROM source_content_revision_document_digests d
            WHERE d.owner_id = c.owner_id AND d.revision_id = c.content_revision_id
              AND d.document_digest = r.document_digest
         ) AS accepted
    FROM current c
    JOIN reading_position_reports r ON r.owner_id = c.owner_id AND r.book_id = c.book_id
    JOIN document_links k ON k.owner_id = r.owner_id AND k.document_digest = r.document_digest AND k.book_id = r.book_id
   WHERE r.source = 'progress_sync'
  UNION ALL
  SELECT s.device_id, s.document_digest, s.received_at AS reported_at,
         EXISTS (
           SELECT 1 FROM source_content_revision_document_digests d
            WHERE d.owner_id = c.owner_id AND d.revision_id = c.content_revision_id
              AND d.document_digest = s.document_digest
         ) AS accepted
    FROM current c
    JOIN read_spans s ON s.owner_id = c.owner_id
    JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest AND k.book_id = c.book_id
),
latest AS (
  SELECT device_id,
         max(reported_at)::timestamptz AS latest_report_at,
         max(reported_at) FILTER (WHERE NOT accepted)::timestamptz AS old_report_at
    FROM report
   GROUP BY device_id
),
another AS (
  SELECT s.device_id, count(*)::bigint AS another_file_count
    FROM current c
    JOIN read_span_placements p ON p.analysis_run_id = c.analysis_run_id AND p.reason = 'another_file'
    JOIN read_spans s ON s.id = p.read_span_id AND s.owner_id = c.owner_id
    JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest AND k.book_id = c.book_id
   WHERE NOT EXISTS (
           SELECT 1 FROM read_span_placements placed
            WHERE placed.read_span_id = p.read_span_id
              AND placed.reason IS NULL
              AND placed.analysis_run_id = c.analysis_run_id)
   GROUP BY s.device_id
)
SELECT dv.name::text AS device_name,
       COALESCE(l.old_report_at, 'epoch'::timestamptz)::timestamptz AS last_report_at,
       COALESCE(a.another_file_count, 0)::bigint AS another_file_count
  FROM latest l
  JOIN current c ON l.latest_report_at > c.became_current_at
  JOIN devices dv ON dv.owner_id = c.owner_id AND dv.id = l.device_id
  LEFT JOIN another a ON a.device_id = l.device_id
 WHERE l.old_report_at IS NOT NULL
   AND l.old_report_at = l.latest_report_at
   AND NOT EXISTS (
           SELECT 1 FROM report r
            WHERE r.device_id = l.device_id
              AND r.accepted
              AND r.reported_at = l.latest_report_at)
 ORDER BY dv.name, dv.id;

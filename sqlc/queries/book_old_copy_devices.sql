-- Book detail's old-copy Device notice (spec #4295). Every read is
-- owner-scoped.

-- name: BookOldCopyDevices :many
-- The Devices reading an older copy of the Book: a Device whose latest report
-- linked to the Book is newer than the moment the Book's current Library file
-- became current and is under a Document digest the Book's current content
-- revision does not accept. A report is a progress sync push (a progress_sync
-- report of the Book or the stored last push for a linked digest, which
-- survives thinning and unlinking) or a Read span; the newest of any is the
-- Device's latest report. A Device whose latest report is under a digest the
-- revision accepts is not named, nor one that has not reported since the file
-- became current. A Book with no current pushed Library file or with a generated
-- classical Library file names no Device. Each row gives the Device's name,
-- its latest report time, and how many of its Read spans from that same copy
-- are unplaced as another file in the current analysis (0 without a current
-- analysis).
WITH current AS (
  SELECT e.book_owner_id::uuid AS owner_id,
         e.book_id::uuid AS book_id,
         NULLIF(e.source_content_revision_id, '')::uuid AS content_revision_id,
         COALESCE(lf.became_current_at, lf.received_at)::timestamptz AS became_current_at
    FROM my_books_evidence e
    JOIN library_files lf
      ON lf.owner_id = e.book_owner_id::uuid AND lf.book_id = e.book_id::uuid
     AND lf.state = 'current' AND lf.provenance <> 'generated'
   WHERE e.book_owner_id = sqlc.arg('owner')::text
     AND e.book_id = sqlc.arg('book')::text
     AND e.source_content_revision_id <> ''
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
    JOIN document_links k ON k.owner_id = r.owner_id AND k.document_digest = r.document_digest AND k.book_id = c.book_id
   WHERE r.source = 'progress_sync'
  UNION ALL
  SELECT kd.device_ref AS device_id, kd.document_digest, kd.pushed_at AS reported_at,
         EXISTS (
           SELECT 1 FROM source_content_revision_document_digests d
            WHERE d.owner_id = c.owner_id AND d.revision_id = c.content_revision_id
              AND d.document_digest = kd.document_digest
         ) AS accepted
    FROM current c
    JOIN kosync_documents kd ON kd.owner_id = c.owner_id AND kd.pushed_at IS NOT NULL
    JOIN document_links k ON k.owner_id = kd.owner_id AND k.document_digest = kd.document_digest AND k.book_id = c.book_id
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
  SELECT DISTINCT ON (device_id)
         device_id, document_digest, reported_at, accepted
    FROM report
   ORDER BY device_id, reported_at DESC, accepted DESC, document_digest DESC
),
another AS (
  SELECT s.device_id, s.document_digest, count(*)::bigint AS another_file_count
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
SELECT dv.name::text AS device_name,
       l.reported_at::timestamptz AS last_report_at,
       COALESCE(a.another_file_count, 0)::bigint AS another_file_count
  FROM latest l
  JOIN current c ON l.reported_at > c.became_current_at
  JOIN devices dv ON dv.owner_id = c.owner_id AND dv.id = l.device_id
  LEFT JOIN another a ON a.device_id = l.device_id AND a.document_digest = l.document_digest
 WHERE NOT l.accepted
 ORDER BY dv.name, dv.id;

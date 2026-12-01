-- Book status reports (#3111, spec #3109, ADR 0153): the status KOReader keeps
-- for a Book on a Device, keyed by Document digest. Every query is scoped to
-- the owner.

-- name: InsertBookStatusReport :execrows
-- Stores one Book status report. The same owner, Device, digest, status, status
-- date and observed time is a duplicate and stores nothing, so zero rows
-- affected means a duplicate.
INSERT INTO book_status_reports (owner_id, device_id, document_digest, status, status_date, observed_at, backfill, received_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('device')::uuid, sqlc.arg('document'), sqlc.arg('status'), sqlc.arg('status_date')::date,
        sqlc.arg('observed_at'), sqlc.arg('backfill'), sqlc.arg('received_at'))
ON CONFLICT (owner_id, device_id, document_digest, status, status_date, observed_at) DO NOTHING;

-- name: GetBookStatusReportID :one
-- The report the caller just stored, by the identity a resend repeats.
SELECT id::text
  FROM book_status_reports
 WHERE owner_id = sqlc.arg('owner')::uuid
   AND device_id = sqlc.arg('device')::uuid
   AND document_digest = sqlc.arg('document')
   AND status = sqlc.arg('status')
   AND status_date = sqlc.arg('status_date')::date
   AND observed_at = sqlc.arg('observed_at')::timestamptz;

-- name: DeviceReportedBookCompleteBefore :one
-- Whether the Device's latest report for the digest before observed_at was
-- Finished. The status date is not consulted: a status the plugin sends again,
-- even with a new observed time or an edited sidecar date, is not a second
-- completion.
SELECT COALESCE((
    SELECT r.status = 'complete'
      FROM book_status_reports r
     WHERE r.owner_id = sqlc.arg('owner')::uuid
       AND r.device_id = sqlc.arg('device')::uuid
       AND r.document_digest = sqlc.arg('document')
       AND r.observed_at < sqlc.arg('observed_at')::timestamptz
     ORDER BY r.observed_at DESC
     LIMIT 1
), false)::boolean;

-- name: GetBookInReadingForDocument :one
-- The Book the owner's linked Document digest belongs to, with the Book's
-- language, only while it is in Reading: a persisted disposition and active My
-- Books membership. A digest linked to a Book outside Reading matches no row.
SELECT b.id::text AS book_id, COALESCE(b.language_tag, '')::text AS language
  FROM document_links l
  JOIN books b ON b.owner_id = l.owner_id AND b.id = l.book_id
  JOIN book_dispositions d ON d.owner_id = b.owner_id AND d.book_id = b.id
  JOIN book_membership m ON m.owner_id = d.owner_id AND m.book_id = d.book_id AND m.state = 'active'
 WHERE l.owner_id = sqlc.arg('owner')::uuid
   AND l.document_digest = sqlc.arg('document');

-- name: GetLatestDeviceCompletion :one
-- The most recent completion the Device recorded for the owner's Book, ordered
-- as Reading history reads the latest completion. A later Reading or On hold
-- report withdraws it.
SELECT h.completion_id::text
  FROM reading_history h
 WHERE h.owner_id = sqlc.arg('owner')::uuid
   AND h.book_id = sqlc.arg('book')::uuid
   AND h.device_id = sqlc.arg('device')::uuid
   AND h.completion_source = 'device'
 ORDER BY h.completed_at DESC, h.completion_id DESC
 LIMIT 1;

-- name: DeleteDeviceReadingCompletion :execrows
-- Withdraws one Device completion by its id, scoped to the owner, Book and
-- Device that recorded it, so a manual completion, a Previously read completion
-- or another Device's completion can never match. Zero rows means there was
-- nothing to withdraw.
DELETE FROM reading_history
 WHERE completion_id = sqlc.arg('completion')::uuid
   AND owner_id = sqlc.arg('owner')::uuid
   AND book_id = sqlc.arg('book')::uuid
   AND device_id = sqlc.arg('device')::uuid
   AND completion_source = 'device';

-- name: CountBookCompletions :one
-- How many completions the Book has, so a withdrawal returns the Book to To
-- Read only when none remain.
SELECT count(*)::bigint
  FROM reading_history
 WHERE owner_id = sqlc.arg('owner')::uuid
   AND book_id = sqlc.arg('book')::uuid;

-- name: InsertDeviceReadingCompletion :execrows
-- Appends the completion a Device's Finished Book status records, with the
-- Device, digest and report that produced it. One report records at most one
-- completion, so a retry stores nothing.
INSERT INTO reading_history(owner_id, language, book_id, completed_at, completion_source, device_id, document_digest, status_report_id)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('language'), sqlc.arg('book')::uuid, sqlc.arg('completed_at')::timestamptz, 'device',
        sqlc.arg('device')::uuid, sqlc.arg('document')::text, sqlc.arg('status_report')::uuid)
ON CONFLICT (status_report_id) DO NOTHING;

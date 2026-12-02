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

-- name: DeviceReportedBookReadingAfter :one
-- Whether the Device reported the digest as Reading or On hold after this
-- Finished report was observed and within one day of its status date: the
-- learner had already taken Finished back, so the late Finished report records
-- nothing. The day bound keeps a later reread from suppressing an earlier
-- completion. Comparing observed times rather than arrival order makes the
-- result independent of the order reports reach the server.
SELECT EXISTS (
    SELECT 1
      FROM book_status_reports r
     WHERE r.owner_id = sqlc.arg('owner')::uuid
       AND r.device_id = sqlc.arg('device')::uuid
       AND r.document_digest = sqlc.arg('document')
       AND r.status IN ('reading', 'abandoned')
       AND r.observed_at > sqlc.arg('observed_at')::timestamptz
       AND abs(r.status_date - sqlc.arg('status_date')::date) <= 1
)::boolean;

-- name: BookHasCompletionOnOrAfterDate :one
-- Whether the Book has a Reading completion on or after a status date, the
-- condition a backfill Finished report defers to. completed_at is a timestamptz
-- and the status date is a calendar date with no zone, so the comparison is by
-- UTC calendar day: a backfill completion is dated noon UTC on its status date,
-- so any completion falling on that day in UTC is on or after it.
SELECT EXISTS (
    SELECT 1
      FROM reading_history h
     WHERE h.owner_id = sqlc.arg('owner')::uuid
       AND h.book_id = sqlc.arg('book')::uuid
       AND (h.completed_at AT TIME ZONE 'UTC')::date >= sqlc.arg('status_date')::date
)::boolean;

-- name: ListUnappliedBackfillBookStatusReportsForDigest :many
-- The stored backfill Finished reports for one owner's digest that the server
-- has not applied yet, for applying when the digest links. A report applied at
-- receipt is already marked, so it is never applied twice. Ordering is the
-- order they are applied: oldest status date first, then the time the plugin
-- saw the change, then the report ID. Oldest first lets a later backfill record
-- a reread while an earlier completion blocks only a report of its own date or
-- earlier.
SELECT r.id::text AS id,
       r.owner_id::text AS owner,
       r.device_id::text AS device,
       r.document_digest AS document,
       r.status_date,
       r.observed_at
  FROM book_status_reports r
 WHERE r.owner_id = sqlc.arg('owner')::uuid
   AND r.document_digest = sqlc.arg('document')
   AND r.backfill
   AND r.status = 'complete'
   AND r.applied_at IS NULL
 ORDER BY r.status_date, r.observed_at, r.id;

-- name: ListDigestLiveBookStatusReports :many
-- The owner's stored live Book status reports of the digest that the server has
-- not applied yet, oldest first, for the reports a new Document link applies to
-- its Book. A report applied while its digest was linked is marked, so
-- relinking never replays it. Time order is the observed time the plugin
-- reported, then the time the server received the report, then the stored row:
-- the order the statuses changed, not the order they arrived. Backfill reports
-- are applied separately, oldest status date first.
SELECT id::text AS id, device_id::text AS device_id, status, status_date, observed_at
  FROM book_status_reports
 WHERE owner_id = sqlc.arg('owner')::uuid
   AND document_digest = sqlc.arg('document')
   AND NOT backfill
   AND applied_at IS NULL
 ORDER BY observed_at, received_at, id;

-- name: MarkBookStatusReportApplied :exec
-- Records that the server applied the report to the Book its digest was linked
-- to, so a later link applies it no more. A report is applied at most once.
UPDATE book_status_reports
   SET applied_at = now()
 WHERE id = sqlc.arg('report')::uuid
   AND applied_at IS NULL;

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
-- The most recent completion the Device recorded for the owner's Book, among
-- those whose Finished report was observed before this Reading or On hold
-- report: a report takes back only a completion it was observed after, so
-- arrival order does not matter. The producing report's status date comes with
-- it, so the caller can leave a reread alone. Ordering is the order Reading
-- history reads the latest completion.
SELECT h.completion_id::text AS completion_id, r.status_date
  FROM reading_history h
  JOIN book_status_reports r ON r.id = h.status_report_id
 WHERE h.owner_id = sqlc.arg('owner')::uuid
   AND h.book_id = sqlc.arg('book')::uuid
   AND h.device_id = sqlc.arg('device')::uuid
   AND h.completion_source = 'device'
   AND r.observed_at < sqlc.arg('observed_at')::timestamptz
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

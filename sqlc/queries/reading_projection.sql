-- Reading state projection facts (ADR 0153). Every query is owner-scoped and
-- reads only Books in Reading: active My Books membership, alone.

-- name: ListReadingProjectionBooks :many
-- Each Book in Reading with the facts the projection needs: its chosen Book
-- language, and whether it is Classical and so has no Document digest.
SELECT b.id::text AS book_id,
       CASE WHEN b.language_state = 'chosen' THEN COALESCE(b.language_tag, '')::text ELSE ''::text END AS language,
       EXISTS (
         SELECT 1 FROM book_reading_units bru
          WHERE bru.owner_id = b.owner_id AND bru.book_id = b.id
       )::boolean AS classical
  FROM books b
  JOIN book_membership m ON m.owner_id = b.owner_id AND m.book_id = b.id AND m.state = 'active'
 WHERE b.owner_id = sqlc.arg('owner')::uuid
 ORDER BY b.id;

-- name: ListReadingProjectionCompletions :many
-- The Reading completions of the Books in Reading, of every source.
SELECT h.book_id::text AS book_id,
       h.completed_at,
       h.completion_source::text AS source,
       COALESCE(h.device_id::text, '')::text AS device_id
  FROM reading_history h
  JOIN book_membership m ON m.owner_id = h.owner_id AND m.book_id = h.book_id AND m.state = 'active'
 WHERE h.owner_id = sqlc.arg('owner')::uuid
 ORDER BY h.book_id, h.completed_at, h.completion_id;

-- name: ListReadingProjectionStatusReports :many
-- Every Book status report of the Books in Reading's linked Document digests,
-- from every Device, including first-run backfill reports.
SELECT l.book_id::text AS book_id,
       r.document_digest,
       r.device_id::text AS device_id,
       r.status,
       r.status_date,
       r.observed_at
  FROM book_status_reports r
  JOIN document_links l ON l.owner_id = r.owner_id AND l.document_digest = r.document_digest
  JOIN book_membership m ON m.owner_id = l.owner_id AND m.book_id = l.book_id AND m.state = 'active'
 WHERE r.owner_id = sqlc.arg('owner')::uuid
 ORDER BY l.book_id, r.status_date, r.observed_at, r.id;

-- name: ListReadingProjectionDaySpans :many
-- The Reading time of the Books in Reading's linked Document digests, per
-- Reading day and Berlin calendar start date. Splitting each Reading day at the
-- calendar midnight keeps the run-start filter exact: the morning part of a
-- Reading day can fall after the run began while its evening part does not.
SELECT l.book_id::text AS book_id,
       ((p.started_at AT TIME ZONE sqlc.arg('zone')::text) - make_interval(hours => sqlc.arg('start_hour')::int))::date AS day,
       (p.started_at AT TIME ZONE sqlc.arg('zone')::text)::date AS start_date,
       SUM(p.duration_seconds)::bigint AS seconds,
       MAX(p.started_at + make_interval(secs => p.duration_seconds))::timestamptz AS latest_end
  FROM page_visits p
  JOIN document_links l ON l.owner_id = p.owner_id AND l.document_digest = p.document_digest
  JOIN book_membership m ON m.owner_id = l.owner_id AND m.book_id = l.book_id AND m.state = 'active'
 WHERE p.owner_id = sqlc.arg('owner')::uuid
 GROUP BY l.book_id, day, start_date
 ORDER BY l.book_id, day, start_date;

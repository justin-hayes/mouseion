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

-- name: ListReadingProjectionVisits :many
-- The Page visits of the Books in Reading's linked Document digests, which give
-- each Reading day's Reading time.
SELECT l.book_id::text AS book_id,
       p.started_at,
       p.duration_seconds
  FROM page_visits p
  JOIN document_links l ON l.owner_id = p.owner_id AND l.document_digest = p.document_digest
  JOIN book_membership m ON m.owner_id = l.owner_id AND m.book_id = l.book_id AND m.state = 'active'
 WHERE p.owner_id = sqlc.arg('owner')::uuid
 ORDER BY l.book_id, p.started_at;

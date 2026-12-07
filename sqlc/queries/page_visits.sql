-- Page visits (ADR 0143, spec #2908): the statistics the KOReader plugin sends,
-- keyed by Document digest. Every query is scoped to the owner.

-- name: InsertPageVisit :execrows
-- Stores one Page visit. The same owner, digest, page and start is a duplicate
-- and stores nothing, so zero rows affected means a duplicate.
INSERT INTO page_visits (owner_id, document_digest, device_id, page, total_pages, started_at, duration_seconds, received_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('document'), sqlc.arg('device')::uuid, sqlc.arg('page')::int, sqlc.arg('total_pages')::int,
        sqlc.arg('started_at'), sqlc.arg('duration_seconds')::int, sqlc.arg('received_at'))
ON CONFLICT (owner_id, document_digest, page, started_at) DO NOTHING;

-- name: UpsertStatisticsDocument :exec
-- Records what statistics know of a document: the same title and authors again
-- refreshes the language, page count and last-seen time.
INSERT INTO statistics_documents (owner_id, document_digest, title, authors, language, pages, last_seen_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('document'), sqlc.arg('title'), sqlc.arg('authors'), sqlc.arg('language'), sqlc.arg('pages')::int, sqlc.arg('seen_at'))
ON CONFLICT (owner_id, document_digest, title, authors)
DO UPDATE SET language = EXCLUDED.language, pages = EXCLUDED.pages, last_seen_at = EXCLUDED.last_seen_at;

-- name: BookReadingSeconds :one
-- The Book's Reading time in seconds: the durations of the Page visits of its
-- linked digests, and how many visits there are.
SELECT COALESCE(SUM(p.duration_seconds), 0)::bigint AS seconds, COUNT(*)::bigint AS visits
  FROM page_visits p
  JOIN document_links k ON k.owner_id = p.owner_id AND k.document_digest = p.document_digest
 WHERE p.owner_id = sqlc.arg('owner')::uuid
   AND k.book_id = sqlc.arg('book')::uuid;

-- name: BookReadingDaySummary :one
-- How many Reading days the Book has and the latest. A Reading day is the
-- Berlin calendar date of the visit's start, shifted back by the Study day's
-- start hour, so a visit before that hour counts for the day before. Wall-clock
-- arithmetic on the local time keeps it right across daylight-saving changes.
SELECT COUNT(DISTINCT d.day)::bigint AS days, MAX(d.day)::date AS last_day
  FROM (SELECT ((p.started_at AT TIME ZONE sqlc.arg('zone')::text) - make_interval(hours => sqlc.arg('start_hour')::int))::date AS day
          FROM page_visits p
          JOIN document_links k ON k.owner_id = p.owner_id AND k.document_digest = p.document_digest
         WHERE p.owner_id = sqlc.arg('owner')::uuid
           AND k.book_id = sqlc.arg('book')::uuid) d;

-- name: ListBookReadingDays :many
-- One page of the Book's Reading days, newest first, with each day's seconds.
SELECT d.day::date AS day, SUM(d.duration_seconds)::bigint AS seconds
  FROM (SELECT ((p.started_at AT TIME ZONE sqlc.arg('zone')::text) - make_interval(hours => sqlc.arg('start_hour')::int))::date AS day,
               p.duration_seconds
          FROM page_visits p
          JOIN document_links k ON k.owner_id = p.owner_id AND k.document_digest = p.document_digest
         WHERE p.owner_id = sqlc.arg('owner')::uuid
           AND k.book_id = sqlc.arg('book')::uuid) d
 GROUP BY d.day
 ORDER BY d.day DESC
 LIMIT sqlc.arg('row_limit')::int OFFSET sqlc.arg('row_offset')::int;

-- name: ListLanguageReadingDays :many
-- The Reading time of every Book in the language, one row per Reading day (the
-- day as BookReadingDaySummary names it), oldest first, for the Page visits
-- that started in [since, until). A Book counts through the Document link, so an
-- unlinked Document never does; a Book removed from Reading still counts, as
-- the time was recorded. The language is the Book's chosen language, never
-- statistics_documents, which can hold several rows per digest.
SELECT d.day::date AS day, SUM(d.duration_seconds)::bigint AS seconds
  FROM (SELECT ((p.started_at AT TIME ZONE sqlc.arg('zone')::text) - make_interval(hours => sqlc.arg('start_hour')::int))::date AS day,
               p.duration_seconds
          FROM page_visits p
          JOIN document_links k ON k.owner_id = p.owner_id AND k.document_digest = p.document_digest
          JOIN books b ON b.owner_id = k.owner_id AND b.id = k.book_id
         WHERE p.owner_id = sqlc.arg('owner')::uuid
           AND b.language_state = 'chosen'
           AND b.language_tag = sqlc.arg('language')::text
           AND p.started_at >= sqlc.arg('since')::timestamptz
           AND p.started_at < sqlc.arg('until')::timestamptz) d
 GROUP BY d.day
 ORDER BY d.day;

-- name: ListDigestDayPageVisits :many
-- The owner's stored Page visits of the digest that started on the Reading day
-- (the day as BookReadingDaySummary names it), with the Device that sent each.
SELECT p.page, p.total_pages, p.started_at, p.duration_seconds, p.device_id::text AS device_id
  FROM page_visits p
 WHERE p.owner_id = sqlc.arg('owner')::uuid
   AND p.document_digest = sqlc.arg('document')
   AND ((p.started_at AT TIME ZONE sqlc.arg('zone')::text) - make_interval(hours => sqlc.arg('start_hour')::int))::date = sqlc.arg('reading_day')::date;

-- name: ListDigestPageVisits :many
-- All the owner's stored Page visits of the digest, with the Device that sent
-- each, for the statistics reports a new Document link starts with.
SELECT p.page, p.total_pages, p.started_at, p.duration_seconds, p.device_id::text AS device_id
  FROM page_visits p
 WHERE p.owner_id = sqlc.arg('owner')::uuid
   AND p.document_digest = sqlc.arg('document');

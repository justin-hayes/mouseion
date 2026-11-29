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

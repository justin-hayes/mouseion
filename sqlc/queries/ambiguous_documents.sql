-- Ambiguous documents (ADR 0143, spec #2873): a pushed Document digest that
-- two or more of the owner's Books carry in a content revision, current or
-- superseded. Ambiguity is computed here, never stored. Every query is scoped
-- to the owner.

-- "Books carrying this digest" (source_materials joined to
-- source_content_revisions on the digest, book_id not null) is written out in
-- ambiguous_documents.sql, unlinked_documents.sql and document_links.sql.
-- sqlc has no way to share a fragment between queries short of a view, which
-- needs a migration, so the three copies stay and must change together.

-- name: ListAmbiguousDocumentCandidates :many
-- The owner's undismissed, unlinked pushed digests that several Books carry,
-- one row per carrying Book, newest push first.
SELECT k.document_digest, COALESCE(NULLIF(k.title, ''), st.title, '')::text AS title,
       COALESCE(NULLIF(k.authors, ''), st.authors, '')::text AS authors, k.filename,
       COALESCE(k.percentage, 0)::float8 AS percentage, COALESCE(k.device, '')::text AS device,
       d.name AS device_name, k.pushed_at, (k.pushed_at IS NOT NULL)::boolean AS has_position,
       b.id::text AS book_id, b.title AS book_title
  FROM kosync_documents k
  JOIN devices d ON d.owner_id = k.owner_id AND d.id = k.device_ref
  LEFT JOIN LATERAL (
       SELECT t.title, t.authors
         FROM statistics_documents t
        WHERE t.owner_id = k.owner_id AND t.document_digest = k.document_digest
        ORDER BY t.last_seen_at DESC, t.title COLLATE "C", t.authors COLLATE "C"
        LIMIT 1
       ) st ON true
  JOIN books b ON b.owner_id = k.owner_id
   AND b.id IN (
       SELECT s.book_id
         FROM source_materials s
         JOIN source_content_revisions r ON r.owner_id = s.owner_id AND r.source_material_id = s.id
        WHERE s.owner_id = k.owner_id AND r.document_digest = k.document_digest AND s.book_id IS NOT NULL)
 WHERE k.owner_id = sqlc.arg('owner')::uuid
   AND k.dismissed_at IS NULL
   AND (SELECT count(DISTINCT s.book_id)
          FROM source_materials s
          JOIN source_content_revisions r ON r.owner_id = s.owner_id AND r.source_material_id = s.id
         WHERE s.owner_id = k.owner_id AND r.document_digest = k.document_digest AND s.book_id IS NOT NULL) >= 2
   AND NOT EXISTS (
       SELECT 1 FROM document_links l
        WHERE l.owner_id = k.owner_id AND l.document_digest = k.document_digest)
 ORDER BY k.pushed_at DESC NULLS LAST, k.document_digest, b.title, b.id;

-- name: CountDigestCarryingBooks :one
-- How many of the owner's Books carry the digest, and whether the chosen Book
-- is one of them, read in one statement.
SELECT count(DISTINCT s.book_id)::int AS carrying_books,
       COALESCE(bool_or(s.book_id = sqlc.arg('book')::uuid), false)::boolean AS chosen_carries
  FROM source_materials s
  JOIN source_content_revisions r ON r.owner_id = s.owner_id AND r.source_material_id = s.id
 WHERE s.owner_id = sqlc.arg('owner')::uuid
   AND r.document_digest = sqlc.arg('document')::text
   AND s.book_id IS NOT NULL;

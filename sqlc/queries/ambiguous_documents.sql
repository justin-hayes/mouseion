-- Ambiguous documents (ADR 0143, spec #2873, spec #2908): a pushed Document
-- digest that two or more of the owner's Books carry in a content revision,
-- current or superseded, or that statistics report under several titles. The
-- first kind is computed here, the second in Go from the titles below. Ambiguity
-- is never stored. Every query is scoped to the owner.

-- "Books carrying this digest" (source_materials joined to
-- source_content_revisions and its digest set on the digest, book_id not null) is written out in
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
         JOIN source_content_revision_document_digests dd ON dd.owner_id = r.owner_id AND dd.revision_id = r.revision_id
        WHERE s.owner_id = k.owner_id AND dd.document_digest = k.document_digest AND s.book_id IS NOT NULL)
 WHERE k.owner_id = sqlc.arg('owner')::uuid
   AND k.dismissed_at IS NULL
   AND (SELECT count(DISTINCT s.book_id)
          FROM source_materials s
          JOIN source_content_revisions r ON r.owner_id = s.owner_id AND r.source_material_id = s.id
          JOIN source_content_revision_document_digests dd ON dd.owner_id = r.owner_id AND dd.revision_id = r.revision_id
         WHERE s.owner_id = k.owner_id AND dd.document_digest = k.document_digest AND s.book_id IS NOT NULL) >= 2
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
  JOIN source_content_revision_document_digests dd ON dd.owner_id = r.owner_id AND dd.revision_id = r.revision_id
 WHERE s.owner_id = sqlc.arg('owner')::uuid
   AND dd.document_digest = sqlc.arg('document')::text
   AND s.book_id IS NOT NULL;

-- name: ListMultiDocumentStatisticsTitles :many
-- The titles of the owner's statistics documents under every digest that more
-- than one statistics document reports, one row per document. Whether the
-- titles differ is decided in Go, with the title normaliser SQL cannot call.
SELECT t.document_digest, t.title
  FROM statistics_documents t
 WHERE t.owner_id = sqlc.arg('owner')::uuid
   AND t.document_digest IN (
       SELECT c.document_digest
         FROM statistics_documents c
        WHERE c.owner_id = sqlc.arg('owner')::uuid
        GROUP BY c.document_digest
       HAVING count(*) > 1)
 ORDER BY t.document_digest, t.title COLLATE "C";

-- name: ListStatisticsDocumentTitles :many
-- The titles of the owner's statistics documents under one digest.
SELECT title
  FROM statistics_documents
 WHERE owner_id = sqlc.arg('owner')::uuid
   AND document_digest = sqlc.arg('document')::text
 ORDER BY title COLLATE "C";

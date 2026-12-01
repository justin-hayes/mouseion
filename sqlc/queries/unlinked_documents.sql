-- Unlinked documents (ADR 0143, spec #2873): Documents a Device pushed that no
-- Document link joins to a Book. Every query is scoped to the owner.

-- "Books carrying this digest" (source_materials joined to
-- source_content_revisions and its digest set on the digest, book_id not null) is written out in
-- ambiguous_documents.sql, unlinked_documents.sql and document_links.sql.
-- sqlc has no way to share a fragment between queries short of a view, which
-- needs a migration, so the three copies stay and must change together.

-- name: ListUnlinkedDocuments :many
-- The owner's undismissed Documents (pushed or only registered by the plugin)
-- with no link, newest push first, plugin-only ones after the pushed ones,
-- with the metadata the push sent, the Device that pushed and how many of the
-- owner's Books carry the digest in any content revision. A digest that two or
-- more Books carry is ambiguous and is left out here; the ambiguity ticket
-- reads the same count. A document's title and authors that kosync and the
-- plugin's Lookups sent none of come from the statistics document seen most
-- recently under the digest.
SELECT k.document_digest, COALESCE(NULLIF(k.title, ''), st.title, '')::text AS title,
       COALESCE(NULLIF(k.authors, ''), st.authors, '')::text AS authors, k.filename,
       COALESCE(k.percentage, 0)::float8 AS percentage, COALESCE(k.device, '')::text AS device,
       d.name AS device_name, k.pushed_at, (k.pushed_at IS NOT NULL)::boolean AS has_position, c.carrying_books
  FROM kosync_documents k
  JOIN devices d ON d.owner_id = k.owner_id AND d.id = k.device_ref
  LEFT JOIN LATERAL (
       SELECT t.title, t.authors
         FROM statistics_documents t
        WHERE t.owner_id = k.owner_id AND t.document_digest = k.document_digest
        ORDER BY t.last_seen_at DESC, t.title COLLATE "C", t.authors COLLATE "C"
        LIMIT 1
       ) st ON true
 CROSS JOIN LATERAL (
       SELECT count(DISTINCT s.book_id)::int AS carrying_books
         FROM source_materials s
         JOIN source_content_revisions r ON r.owner_id = s.owner_id AND r.source_material_id = s.id
         JOIN source_content_revision_document_digests dd ON dd.owner_id = r.owner_id AND dd.revision_id = r.revision_id
        WHERE s.owner_id = k.owner_id
          AND dd.document_digest = k.document_digest
          AND s.book_id IS NOT NULL
       ) c
 WHERE k.owner_id = sqlc.arg('owner')::uuid
   AND k.dismissed_at IS NULL
   AND c.carrying_books < 2
   AND NOT EXISTS (
       SELECT 1 FROM document_links l
        WHERE l.owner_id = k.owner_id AND l.document_digest = k.document_digest)
 ORDER BY k.pushed_at DESC NULLS LAST, k.document_digest;

-- name: LockUndismissedKosyncDocument :one
-- Locks the owner's pushed, undismissed Document so a push or another link of
-- the digest waits. No row means nothing to link.
SELECT document_digest
  FROM kosync_documents
 WHERE owner_id = sqlc.arg('owner')::uuid
   AND document_digest = sqlc.arg('document')
   AND dismissed_at IS NULL
   FOR UPDATE;

-- name: DismissKosyncDocument :execrows
-- Dismisses the owner's pushed Document that no link joins to a Book. An
-- unknown digest, another owner's, a linked one and one already dismissed match
-- no row. The row stays, so pushes keep updating it and KOReader's sync works.
UPDATE kosync_documents k
   SET dismissed_at = sqlc.arg('at')
 WHERE k.owner_id = sqlc.arg('owner')::uuid
   AND k.document_digest = sqlc.arg('document')
   AND k.dismissed_at IS NULL
   AND NOT EXISTS (
       SELECT 1 FROM document_links l
        WHERE l.owner_id = k.owner_id AND l.document_digest = k.document_digest);

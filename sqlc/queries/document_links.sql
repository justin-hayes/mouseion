-- Document links (ADR 0143, spec #2873): a learner's Document digest joined to
-- one of their Books. Every query is scoped to the owner.

-- "Books carrying this digest" (source_materials joined to
-- source_content_revisions and its digest set on the digest, book_id not null) is written out in
-- ambiguous_documents.sql, unlinked_documents.sql and document_links.sql.
-- sqlc has no way to share a fragment between queries short of a view, which
-- needs a migration, so the three copies stay and must change together.

-- name: GetDocumentLinkBook :one
-- The Book the owner's Document digest is linked to.
SELECT book_id
  FROM document_links
 WHERE owner_id = sqlc.arg('owner')::uuid
   AND document_digest = sqlc.arg('document');

-- name: KosyncDocumentDismissed :one
-- Whether the learner dismissed the pushed Document, so a push never links it.
SELECT EXISTS (
    SELECT 1 FROM kosync_documents
     WHERE owner_id = sqlc.arg('owner')::uuid
       AND document_digest = sqlc.arg('document')
       AND dismissed_at IS NOT NULL
);

-- name: ListBooksCarryingDocumentDigest :many
-- Up to two distinct Books of the owner with a content revision, current or
-- superseded, that carries the digest, in or out of Reading. Two are enough to
-- tell one Book from several.
SELECT DISTINCT s.book_id::text AS book_id
  FROM source_materials s
  JOIN source_content_revisions r ON r.owner_id = s.owner_id AND r.source_material_id = s.id
  JOIN source_content_revision_document_digests dd ON dd.owner_id = r.owner_id AND dd.revision_id = r.revision_id
 WHERE s.owner_id = sqlc.arg('owner')::uuid
   AND dd.document_digest = sqlc.arg('document')::text
   AND s.book_id IS NOT NULL
 ORDER BY 1
 LIMIT 2;

-- name: InsertDocumentLink :execrows
-- Links the digest to the Book. A digest already linked keeps its link.
INSERT INTO document_links (owner_id, document_digest, book_id, how)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('document'), sqlc.arg('book')::uuid, sqlc.arg('how'))
ON CONFLICT (owner_id, document_digest) DO NOTHING;

-- name: InsertProgressSyncReportFromPush :execrows
-- Records the owner's stored push for the digest as a progress_sync Position
-- report of the Book, at the time of the push. A document only the plugin
-- registered has no push and records nothing.
INSERT INTO reading_position_reports (owner_id, book_id, source, fraction, recorded_at, device_id, document_digest, progress)
SELECT k.owner_id, sqlc.arg('book')::uuid, 'progress_sync', k.percentage::numeric(7,6), k.pushed_at, k.device_ref, k.document_digest, k.progress
  FROM kosync_documents k
 WHERE k.owner_id = sqlc.arg('owner')::uuid
   AND k.document_digest = sqlc.arg('document')
   AND k.pushed_at IS NOT NULL;

-- name: ListBookDocumentLinks :many
-- The Book's Document links with the Device of the digest's last push and when
-- it was pushed, oldest link first.
SELECT l.document_digest, l.how, l.created_at, k.pushed_at AS last_push_at, d.name AS device_name
  FROM document_links l
  LEFT JOIN kosync_documents k ON k.owner_id = l.owner_id AND k.document_digest = l.document_digest
  LEFT JOIN devices d ON d.owner_id = k.owner_id AND d.id = k.device_ref
 WHERE l.owner_id = sqlc.arg('owner')::uuid
   AND l.book_id = sqlc.arg('book')::uuid
 ORDER BY l.created_at, l.document_digest;

-- name: ListConfirmedDocumentLinks :many
-- The owner's confirmed Document links with the Book's title and the Device of
-- the digest's last push, oldest link first.
SELECT l.document_digest, l.book_id::text AS book_id, b.title AS book_title,
       d.name AS device_name, k.pushed_at AS last_push_at
  FROM document_links l
  JOIN books b ON b.owner_id = l.owner_id AND b.id = l.book_id
  LEFT JOIN kosync_documents k ON k.owner_id = l.owner_id AND k.document_digest = l.document_digest
  LEFT JOIN devices d ON d.owner_id = k.owner_id AND d.id = k.device_ref
 WHERE l.owner_id = sqlc.arg('owner')::uuid
   AND l.how = 'confirmed'
 ORDER BY l.created_at, l.document_digest;

-- name: DeleteConfirmedDocumentLink :execrows
-- Deletes the owner's confirmed link of the digest to the Book. An automatic
-- link, a link of another Book and another owner's link match no row.
DELETE FROM document_links
 WHERE owner_id = sqlc.arg('owner')::uuid
   AND book_id = sqlc.arg('book')::uuid
   AND document_digest = sqlc.arg('document')
   AND how = 'confirmed';

-- name: DeleteDevicePositionReportsForDocument :execrows
-- Deletes the Book's progress_sync and statistics reports of the digest. Manual reports carry
-- no digest and other digests' reports differ, so neither matches.
DELETE FROM reading_position_reports
 WHERE owner_id = sqlc.arg('owner')::uuid
   AND book_id = sqlc.arg('book')::uuid
   AND source IN ('progress_sync', 'statistics')
   AND document_digest = sqlc.arg('document')::text;

-- name: LockKosyncDocuments :many
-- Locks the owner's stored push for the digest, dismissed or not, so a
-- concurrent push waits. No row means no push is in flight to wait for.
SELECT document_digest
  FROM kosync_documents
 WHERE owner_id = sqlc.arg('owner')::uuid
   AND document_digest = sqlc.arg('document')
   FOR UPDATE;

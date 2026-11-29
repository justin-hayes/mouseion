-- Kosync progress (ADR 0143, spec #2873). One row per owner and Document
-- digest; every query is scoped to the owner.

-- name: UpsertKosyncDocument :exec
-- Last write wins. The metadata columns change only when the push sent a
-- non-empty value, so a push without metadata never erases a stored title.
INSERT INTO kosync_documents (owner_id, document_digest, progress, percentage, device, device_id, device_ref, pushed_at, title, authors, filename)
VALUES (sqlc.arg('owner'), sqlc.arg('document'), sqlc.arg('progress')::text, sqlc.arg('percentage')::float8, sqlc.arg('device')::text, sqlc.arg('device_id')::text,
        sqlc.arg('device_ref'), sqlc.arg('pushed_at')::timestamptz, sqlc.arg('title'), sqlc.arg('authors'), sqlc.arg('filename'))
ON CONFLICT (owner_id, document_digest) DO UPDATE
   SET progress = EXCLUDED.progress,
       percentage = EXCLUDED.percentage,
       device = EXCLUDED.device,
       device_id = EXCLUDED.device_id,
       device_ref = EXCLUDED.device_ref,
       pushed_at = EXCLUDED.pushed_at,
       title = COALESCE(NULLIF(EXCLUDED.title, ''), kosync_documents.title),
       authors = COALESCE(NULLIF(EXCLUDED.authors, ''), kosync_documents.authors),
       filename = COALESCE(NULLIF(EXCLUDED.filename, ''), kosync_documents.filename);

-- name: GetKosyncDocument :one
-- The owner's last push for a Document digest. A document only the plugin
-- registered has no push and matches no row.
SELECT document_digest, progress::text AS progress, percentage::float8 AS percentage,
       device::text AS device, device_id::text AS device_id, pushed_at::timestamptz AS pushed_at
  FROM kosync_documents
 WHERE owner_id = sqlc.arg('owner')
   AND document_digest = sqlc.arg('document')
   AND pushed_at IS NOT NULL;

-- name: RegisterKosyncDocument :exec
-- Registers a document the KOReader plugin saw, without a push. A new row holds
-- the plugin's title and authors and the registering Device; an existing row
-- (pushed or not) keeps everything and takes the plugin's title or authors only
-- where kosync sent none.
INSERT INTO kosync_documents (owner_id, document_digest, device_ref, title, authors)
VALUES (sqlc.arg('owner'), sqlc.arg('document'), sqlc.arg('device_ref'), sqlc.arg('title'), sqlc.arg('authors'))
ON CONFLICT (owner_id, document_digest) DO UPDATE
   SET title = COALESCE(NULLIF(kosync_documents.title, ''), EXCLUDED.title),
       authors = COALESCE(NULLIF(kosync_documents.authors, ''), EXCLUDED.authors);

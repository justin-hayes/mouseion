-- Kosync progress (ADR 0143, spec #2873). One row per owner and Document
-- digest; every query is scoped to the owner.

-- name: UpsertKosyncDocument :exec
-- Last write wins. The metadata columns change only when the push sent a
-- non-empty value, so a push without metadata never erases a stored title.
INSERT INTO kosync_documents (owner_id, document_digest, progress, percentage, device, device_id, device_ref, pushed_at, title, authors, filename)
VALUES (sqlc.arg('owner'), sqlc.arg('document'), sqlc.arg('progress'), sqlc.arg('percentage'), sqlc.arg('device'), sqlc.arg('device_id'),
        sqlc.arg('device_ref'), sqlc.arg('pushed_at'), sqlc.arg('title'), sqlc.arg('authors'), sqlc.arg('filename'))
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
-- The owner's last push for a Document digest.
SELECT document_digest, progress, percentage, device, device_id, pushed_at
  FROM kosync_documents
 WHERE owner_id = sqlc.arg('owner')
   AND document_digest = sqlc.arg('document');

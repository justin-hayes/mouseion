-- Book dispositions are owner-scoped learner intent. Legacy workflow
-- mutations synchronize this row until the Journey cutover is complete.

-- name: GetBookDisposition :one
SELECT disposition
FROM book_dispositions
WHERE owner_id = $1 AND book_id = $2;

-- name: GetBookDispositionStateForUpdate :one
SELECT disposition, revision
FROM book_dispositions
WHERE owner_id = $1 AND book_id = $2
FOR UPDATE;

-- name: ListBookDispositions :many
SELECT book_id::text, disposition, revision
FROM book_dispositions
WHERE owner_id = $1;

-- name: UpsertBookDisposition :exec
INSERT INTO book_dispositions(owner_id, book_id, disposition)
VALUES ($1, $2, $3)
ON CONFLICT (owner_id, book_id) DO UPDATE SET
    disposition = EXCLUDED.disposition,
    revision = book_dispositions.revision + CASE WHEN book_dispositions.disposition IS DISTINCT FROM EXCLUDED.disposition THEN 1 ELSE 0 END,
    updated_at = CASE WHEN book_dispositions.disposition IS DISTINCT FROM EXCLUDED.disposition THEN now() ELSE book_dispositions.updated_at END;

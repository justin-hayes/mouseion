-- A Book's cover lives on the Book in book_covers: the image a push gave it,
-- or the image migration 124 copied from the Catalog entry it selected before
-- OPDS catalog connections were retired (ADR 0147). Cover bytes live in the
-- object store under the row's bytes_object_key (ADR 0199), or still in bytes
-- until the startup backfill copies them. Only the authenticated cover
-- endpoint reads them; every other projection is byte-free.

-- name: GetBookCover :one
SELECT state, width, height
FROM book_cover_states
WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book');

-- name: GetBookCoverResource :one
-- The Book's own cover row: a pushed image, or the image copied from the
-- Catalog entry it selected (ADR 0147). No Catalog-entry lookup remains.
SELECT owner_id, book_id, media_type, content_hash, width, height, bytes, bytes_object_key
FROM book_covers
WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book');

-- name: GetActiveBookCoverResource :one
-- As GetBookCoverResource, scoped to the owner's Book.
SELECT pc.owner_id, pc.book_id, pc.media_type, pc.content_hash, pc.width, pc.height, pc.bytes, pc.bytes_object_key
FROM book_covers pc
WHERE pc.owner_id = sqlc.arg('owner') AND pc.book_id = sqlc.arg('book');

-- name: UpsertBookPushedCover :exec
-- A pushed cover replaces the Book's earlier one. The object is written before
-- this upsert commits; the row references it and clears any earlier inline
-- bytes.
INSERT INTO book_covers (owner_id, book_id, media_type, width, height, content_hash, bytes_object_key, updated_at)
VALUES (sqlc.arg('owner'), sqlc.arg('book'), sqlc.arg('media_type'), sqlc.arg('width'), sqlc.arg('height'), sqlc.arg('content_hash'), sqlc.arg('bytes_object_key'), now())
ON CONFLICT (owner_id, book_id) DO UPDATE
SET media_type = EXCLUDED.media_type, width = EXCLUDED.width, height = EXCLUDED.height,
    content_hash = EXCLUDED.content_hash, bytes_object_key = EXCLUDED.bytes_object_key,
    bytes = NULL, updated_at = now();

-- name: ListBookCoversMissingObjectKey :many
-- The startup backfill's work list: every cover row whose bytes have not been
-- copied into the bucket yet.
SELECT owner_id, book_id, bytes
FROM book_covers
WHERE bytes_object_key IS NULL
ORDER BY owner_id, book_id;

-- name: SetBookCoverObjectKey :execrows
-- The backfill's per-row reference update. The guard keeps a rerun, or a
-- concurrent writer, from overwriting an existing reference.
UPDATE book_covers
SET bytes_object_key = sqlc.arg('bytes_object_key')
WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book')
  AND bytes_object_key IS NULL;

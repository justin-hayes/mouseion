-- A Book's cover lives on the Book in book_pushed_covers: the image a push
-- gave it, or the image migration 124 copied from the Catalog entry it selected
-- before OPDS catalog connections were retired (ADR 0147). Cover bytes are read
-- only by the authenticated cover endpoint; every other projection is byte-free.

-- name: GetBookCover :one
SELECT state, width, height
FROM book_cover_states
WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book');

-- name: GetBookCoverResource :one
-- The Book's own cover row: a pushed image, or the image copied from the
-- Catalog entry it selected (ADR 0147). No Catalog-entry lookup remains.
SELECT owner_id, book_id, media_type, content_hash, width, height, bytes
FROM book_pushed_covers
WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book');

-- name: GetActiveBookCoverResource :one
-- As GetBookCoverResource, for an active member only.
SELECT pc.owner_id, pc.book_id, pc.media_type, pc.content_hash, pc.width, pc.height, pc.bytes
FROM book_pushed_covers pc
JOIN book_membership m ON m.owner_id = pc.owner_id AND m.book_id = pc.book_id AND m.state = 'active'
WHERE pc.owner_id = sqlc.arg('owner') AND pc.book_id = sqlc.arg('book');

-- name: UpsertBookPushedCover :exec
-- A pushed cover replaces the Book's earlier one.
INSERT INTO book_pushed_covers (owner_id, book_id, media_type, width, height, content_hash, bytes, updated_at)
VALUES (sqlc.arg('owner'), sqlc.arg('book'), sqlc.arg('media_type'), sqlc.arg('width'), sqlc.arg('height'), sqlc.arg('content_hash'), sqlc.arg('bytes'), now())
ON CONFLICT (owner_id, book_id) DO UPDATE
SET media_type = EXCLUDED.media_type, width = EXCLUDED.width, height = EXCLUDED.height,
    content_hash = EXCLUDED.content_hash, bytes = EXCLUDED.bytes, updated_at = now();


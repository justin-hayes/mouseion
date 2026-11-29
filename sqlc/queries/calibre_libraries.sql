-- Calibre libraries and their credentials (ADR 0144, spec #2934). Every list
-- query is scoped to the owner; the key hash never leaves the database in a list.

-- name: InsertCalibreLibrary :one
-- Stores a new Calibre library. A taken username violates calibre_libraries_username_key.
INSERT INTO calibre_libraries (owner_id, name, username, key_hash)
VALUES (sqlc.arg('owner'), sqlc.arg('name'), sqlc.arg('username'), sqlc.arg('key_hash'))
RETURNING id::text AS id, name, username, created_at, last_push_at, revoked_at;

-- name: ListCalibreLibraries :many
-- The owner's Calibre libraries, revoked ones included, oldest first.
SELECT id::text AS id, name, username, created_at, last_push_at, revoked_at
  FROM calibre_libraries
 WHERE owner_id = sqlc.arg('owner')
 ORDER BY created_at, id;

-- name: GetCalibreLibraryByUsername :one
-- Any Calibre library with the username, revoked ones included; the auth service decides.
SELECT id::text AS id, owner_id::text AS owner_id, name, username, key_hash, created_at, last_push_at, revoked_at
  FROM calibre_libraries
 WHERE username = sqlc.arg('username');

-- name: RevokeCalibreLibrary :execrows
-- Revokes the owner's active Calibre library; a foreign, unknown or already revoked id matches no row.
-- The row is kept: its Books and Library files are unchanged.
UPDATE calibre_libraries
   SET revoked_at = sqlc.arg('revoked_at')
 WHERE owner_id = sqlc.arg('owner')
   AND id = sqlc.arg('id')
   AND revoked_at IS NULL;

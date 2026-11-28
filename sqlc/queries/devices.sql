-- Devices and their credentials (ADR 0143, spec #2868). Every query is scoped
-- to the owner; the key hash never leaves the database in a list.

-- name: InsertDevice :one
-- Stores a new Device. A taken username violates devices_username_key.
INSERT INTO devices (owner_id, name, username, key_hash)
VALUES (sqlc.arg('owner'), sqlc.arg('name'), sqlc.arg('username'), sqlc.arg('key_hash'))
RETURNING id::text AS id, name, username, created_at, last_seen_at, revoked_at;

-- name: ListDevices :many
-- The owner's Devices, revoked ones included, oldest first.
SELECT id::text AS id, name, username, created_at, last_seen_at, revoked_at
  FROM devices
 WHERE owner_id = sqlc.arg('owner')
 ORDER BY created_at, id;

-- name: GetDeviceByUsername :one
-- Any Device with the username, revoked ones included; the auth service decides.
SELECT id::text AS id, owner_id::text AS owner_id, name, username, key_hash, created_at, last_seen_at, revoked_at
  FROM devices
 WHERE username = sqlc.arg('username');

-- name: TouchDeviceLastSeen :exec
-- Records last seen at most once a minute: a newer write inside the minute is a no-op.
UPDATE devices
   SET last_seen_at = sqlc.arg('seen_at')
 WHERE id = sqlc.arg('id')
   AND (last_seen_at IS NULL OR last_seen_at <= sqlc.arg('seen_at')::timestamptz - interval '1 minute');

-- name: RevokeDevice :execrows
-- Revokes the owner's active Device; a foreign, unknown or already revoked id matches no row.
UPDATE devices
   SET revoked_at = sqlc.arg('revoked_at')
 WHERE owner_id = sqlc.arg('owner')
   AND id = sqlc.arg('id')
   AND revoked_at IS NULL;

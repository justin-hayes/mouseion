-- Classical submission locks (ADR 0010). Each serializes the ensure-once
-- submission of one learner's Book through a transaction-scoped advisory lock,
-- so a concurrent submission of either kind waits rather than enqueuing twice.
-- The caller supplies the key text and salt; the salt constants live beside
-- the persistence methods.

-- name: LockClassicalPreparation :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(lock_key)::text, sqlc.arg(salt)::bigint));

-- name: LockClassicalGeneration :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(lock_key)::text, sqlc.arg(salt)::bigint));

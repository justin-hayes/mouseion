-- Classical submission statements (ADR 0010). Each runs in the caller's
-- transaction: the ensure-once locks serialize a submission, and the Reading
-- unit check decides whether publication queues a device file at all. The
-- caller supplies the lock key text and salt; the salt constants live beside
-- the persistence methods.

-- name: LockClassicalPreparation :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(lock_key)::text, sqlc.arg(salt)::bigint));

-- name: LockClassicalGeneration :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(lock_key)::text, sqlc.arg(salt)::bigint));

-- name: ClassicalGenerationBookHasReadingUnit :one
-- Whether the Book has a Reading unit, and so a cut a device file can be
-- generated from. A classical Book without one queues nothing.
SELECT EXISTS (
  SELECT 1
  FROM book_reading_units bru
  WHERE bru.owner_id = sqlc.arg(owner_id)::uuid AND bru.book_id = sqlc.arg(book_id)::uuid
);

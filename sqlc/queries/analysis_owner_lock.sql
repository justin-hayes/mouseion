-- The owner-scoped analysis lock (ADR 0010, ADR 0103). Submission, source
-- structure adoption, analysis update and publication for one learner share
-- one transaction-scoped advisory lock, so the state each decides from cannot
-- change underneath it.

-- name: LockOwnerAnalysis :exec
-- Takes the owner's analysis lock on the caller's transaction. The lock
-- releases when the transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(owner_id)::text, 191));

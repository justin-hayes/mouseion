-- The Study planner's coalesced-trigger lock (ADR 0010). A trigger for one
-- learner and language serializes with another so a job that has not started
-- absorbs it atomically with the signal it must read.

-- name: LockStudyPlannerTrigger :exec
-- Takes the planner's transaction-scoped advisory lock on the caller's
-- transaction. The lock releases when the transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(lock_key)::text, 0));

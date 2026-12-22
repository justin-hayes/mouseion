-- Study Production progress and its review log (ADR 0166, spec #3505, ticket
-- #3506). Production progress is a word's second, separate FSRS memory; a
-- production grade never writes Study progress or the review log.

-- name: ListStudyProduction :many
-- A learner's Production progress in one study language, oldest first. The
-- language lives on the Study progress the row belongs to.
SELECT pp.*
  FROM study_production_progress pp
  JOIN study_progress p ON p.owner_id = pp.owner_id AND p.id = pp.progress_id
 WHERE pp.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')
 ORDER BY pp.created_at, pp.id;

-- name: LockStudyProductionByProgress :one
SELECT * FROM study_production_progress
 WHERE owner_id = sqlc.arg('owner') AND progress_id = sqlc.arg('progress')
 FOR UPDATE;

-- name: InsertStudyProduction :one
-- Creates a word's Production progress at its first grade. A word that is not
-- the learner's, or that already has Production progress, returns no row.
INSERT INTO study_production_progress (owner_id, progress_id, state, due, stability, difficulty, scheduled_days, reps, lapses, remaining_steps, last_review)
SELECT p.owner_id, p.id, sqlc.arg('state'), sqlc.arg('due'), sqlc.arg('stability'), sqlc.arg('difficulty'),
       sqlc.arg('scheduled_days'), sqlc.arg('reps'), sqlc.arg('lapses'), sqlc.arg('remaining_steps'),
       sqlc.narg('last_review')::timestamptz
  FROM study_progress p
 WHERE p.owner_id = sqlc.arg('owner') AND p.id = sqlc.arg('progress')
ON CONFLICT (owner_id, progress_id) DO NOTHING
RETURNING *;

-- name: UpdateStudyProductionMemory :exec
UPDATE study_production_progress
   SET state = sqlc.arg('state'), due = sqlc.arg('due'), stability = sqlc.arg('stability'),
       difficulty = sqlc.arg('difficulty'), scheduled_days = sqlc.arg('scheduled_days'),
       reps = sqlc.arg('reps'), lapses = sqlc.arg('lapses'), remaining_steps = sqlc.arg('remaining_steps'),
       last_review = sqlc.arg('last_review'), updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: AppendStudyProductionReviewLog :execrows
-- The production log records the sentence used as the review log does: the
-- word's Study material always, and the Review context a Review-context
-- sentence came from. A context is written only when it belongs to the word.
-- No row means the Production progress is not the learner's.
-- created_at is stamped at write time under the Study action lock, not at
-- transaction start (now()), so a concurrent grade that acquires the lock after
-- a mark is ordered after it for the Undo later-action check (ADR 0206 §8).
INSERT INTO study_production_review_log (owner_id, production_id, material_id, grade, reviewed_at, study_day, state_before, state_after, context_kind, review_context_id, created_at)
SELECT pp.owner_id, pp.id, p.material_id, sqlc.arg('grade'), sqlc.arg('reviewed_at'),
       sqlc.arg('study_day')::date, sqlc.arg('state_before')::jsonb, sqlc.arg('state_after')::jsonb,
       sqlc.arg('context_kind'), sqlc.narg('review_context')::uuid, clock_timestamp()
  FROM study_production_progress pp
  JOIN study_progress p ON p.owner_id = pp.owner_id AND p.id = pp.progress_id
 WHERE pp.owner_id = sqlc.arg('owner') AND pp.id = sqlc.arg('production')
   AND (sqlc.narg('review_context')::uuid IS NULL
        OR EXISTS (SELECT 1 FROM study_review_context c
                    WHERE c.owner_id = pp.owner_id AND c.id = sqlc.narg('review_context')::uuid
                      AND c.progress_id = pp.progress_id AND c.agreement = 'agrees'));

-- name: ListStudyProductionReviewLog :many
SELECT * FROM study_production_review_log
 WHERE owner_id = sqlc.arg('owner') AND production_id = sqlc.arg('production')
 ORDER BY reviewed_at, created_at, id;

-- name: ListStudyProductionSentenceUses :many
-- Each sentence the owner's Production log has shown in the study language, and
-- when a production card last showed it: the word's Study material under
-- 'introducing', a Review context under 'review-context'. The card's rotation
-- reads this; the log is its only record (ADR 0166 decision 8).
SELECT l.production_id::text AS production_id, l.context_kind,
       COALESCE(l.review_context_id::text, '')::text AS review_context_id,
       max(l.reviewed_at)::timestamptz AS last_used_at
  FROM study_production_review_log l
  JOIN study_production_progress pp ON pp.owner_id = l.owner_id AND pp.id = l.production_id
  JOIN study_progress p ON p.owner_id = pp.owner_id AND p.id = pp.progress_id
 WHERE l.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')
 GROUP BY l.production_id, l.context_kind, l.review_context_id;

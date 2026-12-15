-- Study Production choices (ADR 0192 §3, §4, §5; spec #4092). See migration
-- 000155. A choice is keyed by the word's vocabulary identity and the latest
-- choice for a word wins; it changes no Study progress or Production progress.

-- name: ListStudyProductionChoices :many
-- A learner's Production choices in one study language, ordered
-- deterministically by identity.
SELECT * FROM study_production_choice
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')::text
 ORDER BY canonical_lemma, upos, lexical_discriminator, id;

-- name: LockStudyProductionChoiceOfIdentity :one
-- The learner's choice for a word, locked so setting or undoing it sees the
-- choice that stands and no concurrent write changes it first.
SELECT * FROM study_production_choice
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')::text
   AND canonical_lemma = sqlc.arg('canonical_lemma')::text
   AND upos = sqlc.arg('upos')::text
   AND lexical_discriminator = sqlc.arg('lexical_discriminator')::text
 FOR UPDATE;

-- name: UpsertStudyProductionChoice :one
-- Records the learner's choice for a word. The latest choice wins: a new
-- choice replaces the stored one and strictly advances updated_at. A repeat of
-- the same choice updates no row, so it changes neither chosen_at nor
-- updated_at and returns no row.
INSERT INTO study_production_choice (owner_id, language, canonical_lemma, upos, lexical_discriminator, choice, chosen_at)
VALUES (sqlc.arg('owner'), sqlc.arg('language')::text, sqlc.arg('canonical_lemma')::text, sqlc.arg('upos')::text,
        sqlc.arg('lexical_discriminator')::text, sqlc.arg('choice')::text, sqlc.arg('chosen_at')::timestamptz)
ON CONFLICT (owner_id, language, canonical_lemma, upos, lexical_discriminator) DO UPDATE SET
    choice = EXCLUDED.choice,
    chosen_at = EXCLUDED.chosen_at,
    updated_at = GREATEST(clock_timestamp(), study_production_choice.updated_at + interval '1 microsecond')
 WHERE study_production_choice.choice IS DISTINCT FROM EXCLUDED.choice
RETURNING *;

-- name: GetStudyProductionChoiceByID :one
-- A learner's Production choice row by id, unlocked, so an undo can read the
-- word's identity before it locks the word's Study progress.
SELECT * FROM study_production_choice
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: LockStudyProductionChoiceByID :one
-- A learner's Production choice row by id, locked after the word's Study
-- progress so an undo and a setting see the same serialized row.
SELECT * FROM study_production_choice
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id')
 FOR UPDATE;

-- name: StudyProductionReviewSince :one
-- Whether any Production card was graded in the study language after the
-- instant, so a Production choice's undo window has closed. Times are the
-- database's own clock.
SELECT EXISTS (
    SELECT 1
      FROM study_production_review_log l
      JOIN study_production_progress pp ON pp.owner_id = l.owner_id AND pp.id = l.production_id
      JOIN study_progress p ON p.owner_id = pp.owner_id AND p.id = pp.progress_id
     WHERE l.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')::text
       AND l.created_at > sqlc.arg('since')::timestamptz
)::boolean AS reviewed;

-- name: DeleteStudyProductionChoice :execrows
-- Undo of a choice that replaced none deletes the row (ADR 0192 §4, §5).
DELETE FROM study_production_choice
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: RestoreStudyProductionChoice :one
-- Undo of a choice that replaced another writes the previous choice and its
-- chosen_at back, keeping created_at and strictly advancing updated_at.
UPDATE study_production_choice
   SET choice = sqlc.arg('choice')::text,
       chosen_at = sqlc.arg('chosen_at')::timestamptz,
       updated_at = GREATEST(clock_timestamp(), updated_at + interval '1 microsecond')
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')::text AND id = sqlc.arg('id')
RETURNING *;

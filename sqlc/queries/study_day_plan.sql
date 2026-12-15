-- Daily Study plans (ADR 0193 §2, §3, §5, §11; spec #4093, ticket #4101).
-- A learner has one plan per normalized language and Study day; its entries
-- hold the day's cards in position order.

-- name: ClaimStudyDayPlan :one
-- Creates the day's empty plan unless one already exists for the learner,
-- language and Study day. A conflict returns no row, so the caller knows it
-- lost the claim and must read the committed plan separately.
INSERT INTO study_day_plan (owner_id, language, study_day, no_new_words_today, created_at)
VALUES (sqlc.arg('owner'), sqlc.arg('language')::text, sqlc.arg('study_day')::date,
        sqlc.arg('no_new_words_today')::boolean, sqlc.arg('created_at')::timestamptz)
ON CONFLICT (owner_id, language, study_day) DO NOTHING
RETURNING *;

-- name: GetStudyDayPlan :one
-- The learner's plan for one language and Study day, or no row.
SELECT * FROM study_day_plan
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')::text
   AND study_day = sqlc.arg('study_day')::date;

-- name: LockStudyDayPlan :one
-- Locks the plan row so plan mutations serialize on it. Callers lock a word's
-- Study progress first where one is involved, then the plan.
SELECT * FROM study_day_plan
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id')
 FOR UPDATE;

-- name: ListStudyDayPlanItems :many
-- A plan's entries in position order.
SELECT * FROM study_day_plan_item
 WHERE owner_id = sqlc.arg('owner') AND plan_id = sqlc.arg('plan')
 ORDER BY position;

-- name: InsertStudyDayPlanItem :one
INSERT INTO study_day_plan_item (owner_id, plan_id, position, kind, item_kind, canonical_lemma, upos, lexical_discriminator)
VALUES (sqlc.arg('owner'), sqlc.arg('plan')::uuid, sqlc.arg('position')::bigint, sqlc.arg('kind')::text,
        sqlc.arg('item_kind')::text, sqlc.arg('canonical_lemma')::text, sqlc.arg('upos')::text,
        sqlc.arg('lexical_discriminator')::text)
RETURNING *;

-- name: StartStudyDayPlan :exec
-- Marks when Today first served a card from the plan or its finished state; a
-- later call changes nothing.
UPDATE study_day_plan
   SET started_at = COALESCE(started_at, sqlc.arg('started_at')::timestamptz)
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: ShowStudyDayPlanItem :exec
-- Marks when the server first served the entry as the session's current card;
-- a later call changes nothing.
UPDATE study_day_plan_item
   SET shown_at = COALESCE(shown_at, sqlc.arg('shown_at')::timestamptz)
 WHERE owner_id = sqlc.arg('owner') AND plan_id = sqlc.arg('plan')::uuid AND id = sqlc.arg('id')::uuid;

-- name: AnswerStudyDayPlanItem :execrows
-- Records one committed answer on an active plan entry: Got it stamps
-- completed_at; Again leaves it incomplete. The entry must belong to a plan for
-- the answer's Study day and match the graded word's identity and kind, so an
-- old form never updates yesterday's entry.
UPDATE study_day_plan_item i
   SET completed_at = CASE WHEN sqlc.arg('complete')::boolean
                           THEN COALESCE(i.completed_at, sqlc.arg('answered_at')::timestamptz)
                           ELSE i.completed_at END
  FROM study_day_plan p
 WHERE p.owner_id = i.owner_id AND p.id = i.plan_id
   AND i.owner_id = sqlc.arg('owner') AND i.plan_id = sqlc.arg('plan')::uuid AND i.id = sqlc.arg('item')::uuid
   AND p.study_day = sqlc.arg('study_day')::date
   AND i.kind = sqlc.arg('kind')::text
   AND i.item_kind = sqlc.arg('item_kind')::text
   AND i.canonical_lemma = sqlc.arg('canonical_lemma')::text
   AND i.upos = sqlc.arg('upos')::text
   AND i.lexical_discriminator = sqlc.arg('lexical_discriminator')::text
   AND i.removed_at IS NULL AND i.completed_at IS NULL;

-- name: IncrementStudyDayPlanAnswers :exec
-- Counts one committed answer in the plan's session.
UPDATE study_day_plan
   SET answer_count = answer_count + 1
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: AnswerStudyProductionPlanItem :execrows
-- Records one committed answer on an active Production plan entry: Got it
-- completes it and clears the Again gap; Again leaves it incomplete and sets
-- the answer count after which it returns. The entry must belong to a plan for
-- the answer's Study day and match the word's identity and kind.
UPDATE study_day_plan_item i
   SET completed_at = CASE WHEN sqlc.arg('complete')::boolean
                           THEN COALESCE(i.completed_at, sqlc.arg('answered_at')::timestamptz)
                           ELSE i.completed_at END,
       returns_after = CASE WHEN sqlc.arg('complete')::boolean
                            THEN NULL
                            ELSE sqlc.arg('returns_after')::integer END
  FROM study_day_plan p
 WHERE p.owner_id = i.owner_id AND p.id = i.plan_id
   AND i.owner_id = sqlc.arg('owner') AND i.plan_id = sqlc.arg('plan')::uuid AND i.id = sqlc.arg('item')::uuid
   AND p.study_day = sqlc.arg('study_day')::date
   AND i.kind = sqlc.arg('kind')::text
   AND i.item_kind = sqlc.arg('item_kind')::text
   AND i.canonical_lemma = sqlc.arg('canonical_lemma')::text
   AND i.upos = sqlc.arg('upos')::text
   AND i.lexical_discriminator = sqlc.arg('lexical_discriminator')::text
   AND i.removed_at IS NULL AND i.completed_at IS NULL;

-- name: RemoveIneligibleStudyDayPlanProductionItems :execrows
-- Tombstones every active incomplete Production plan entry for one word and
-- Study day with reason ineligible, without moving its position or faking a
-- grade.
UPDATE study_day_plan_item i
   SET removed_at = COALESCE(i.removed_at, sqlc.arg('removed_at')::timestamptz),
       removed_reason = 'ineligible'
  FROM study_day_plan p
 WHERE p.owner_id = i.owner_id AND p.id = i.plan_id
   AND p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')::text
   AND p.study_day = sqlc.arg('study_day')::date
   AND i.kind IN ('production-review', 'first-production')
   AND i.item_kind = sqlc.arg('item_kind')::text
   AND i.canonical_lemma = sqlc.arg('canonical_lemma')::text
   AND i.upos = sqlc.arg('upos')::text
   AND i.lexical_discriminator = sqlc.arg('lexical_discriminator')::text
   AND i.completed_at IS NULL AND i.removed_at IS NULL;

-- name: RestoreIneligibleStudyDayPlanProductionItems :execrows
-- Clears an ineligible Production tombstone on the same Study day when the
-- word is eligible again (choice undo).
UPDATE study_day_plan_item i
   SET removed_at = NULL, removed_reason = NULL
  FROM study_day_plan p
 WHERE p.owner_id = i.owner_id AND p.id = i.plan_id
   AND p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')::text
   AND p.study_day = sqlc.arg('study_day')::date
   AND i.kind IN ('production-review', 'first-production')
   AND i.item_kind = sqlc.arg('item_kind')::text
   AND i.canonical_lemma = sqlc.arg('canonical_lemma')::text
   AND i.upos = sqlc.arg('upos')::text
   AND i.lexical_discriminator = sqlc.arg('lexical_discriminator')::text
   AND i.completed_at IS NULL AND i.removed_reason = 'ineligible';

-- name: RemoveStudyDayPlanItem :execrows
-- Removes one active incomplete plan entry with its reason, keeping its
-- position and writing no grade.
UPDATE study_day_plan_item
   SET removed_at = COALESCE(removed_at, sqlc.arg('removed_at')::timestamptz),
       removed_reason = sqlc.arg('reason')::text
 WHERE owner_id = sqlc.arg('owner') AND plan_id = sqlc.arg('plan')::uuid AND id = sqlc.arg('item')::uuid
   AND completed_at IS NULL AND removed_at IS NULL;

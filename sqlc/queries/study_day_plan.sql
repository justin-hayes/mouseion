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

-- name: CountIncompleteStudyDayPlanItemsByLanguage :many
-- Counts, in one read across languages, each language's incomplete entries in
-- the daily plan for one Study day: entries neither completed nor removed
-- (ADR 0193 §5). A language with none left is absent, so the due chip stays
-- absent at zero.
SELECT p.language, count(*)::bigint AS remaining
  FROM study_day_plan p
  JOIN study_day_plan_item i ON i.owner_id = p.owner_id AND i.plan_id = p.id
 WHERE p.owner_id = sqlc.arg('owner')
   AND p.study_day = sqlc.arg('study_day')::date
   AND i.completed_at IS NULL
   AND i.removed_at IS NULL
 GROUP BY p.language;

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
-- completed_at and clears any return threshold; Again leaves it incomplete and
-- sets returns_after to the post-increment plan answer count plus AgainGap, the
-- answer count at which it returns. The entry must belong to a plan for the
-- answer's Study day and match the graded word's identity and kind, so an old
-- form never updates yesterday's entry.
UPDATE study_day_plan_item i
   SET completed_at = CASE WHEN sqlc.arg('complete')::boolean
                           THEN COALESCE(i.completed_at, sqlc.arg('answered_at')::timestamptz)
                           ELSE i.completed_at END,
       returns_after = CASE WHEN sqlc.arg('complete')::boolean
                            THEN NULL
                            ELSE p.answer_count + 1 + sqlc.arg('again_gap')::integer END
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

-- name: LockStudyDayPlanOfDay :one
-- Locks the learner's plan for a language and Study day, if one exists, after
-- the word's progress row is locked. A day with no plan returns no row.
SELECT * FROM study_day_plan
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')::text
   AND study_day = sqlc.arg('study_day')::date
 FOR UPDATE;

-- name: RemoveStudyDayPlanItemsForIdentity :execrows
-- Marks a word's active entries in a day's plan as removed for a reason (§7).
-- Completed entries are history and stay as they are; a removed entry is not
-- marked again.
UPDATE study_day_plan_item i
   SET removed_at = sqlc.arg('removed_at')::timestamptz,
       removed_reason = sqlc.arg('removed_reason')::text
  FROM study_day_plan p
 WHERE p.owner_id = i.owner_id AND p.id = i.plan_id
   AND p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')::text
   AND p.study_day = sqlc.arg('study_day')::date
   AND i.item_kind = sqlc.arg('item_kind')::text
   AND i.canonical_lemma = sqlc.arg('canonical_lemma')::text
   AND i.upos = sqlc.arg('upos')::text
   AND i.lexical_discriminator = sqlc.arg('lexical_discriminator')::text
   AND i.completed_at IS NULL AND i.removed_at IS NULL;

-- name: RestoreStudyDayPlanItemsForIdentity :execrows
-- Clears the removal of a word's entries removed for one reason in a day's
-- plan, for a same-day undo (§7). Entries completed or removed for another
-- reason stay as they are.
UPDATE study_day_plan_item i
   SET removed_at = NULL,
       removed_reason = NULL
  FROM study_day_plan p
 WHERE p.owner_id = i.owner_id AND p.id = i.plan_id
   AND p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')::text
   AND p.study_day = sqlc.arg('study_day')::date
   AND i.item_kind = sqlc.arg('item_kind')::text
   AND i.canonical_lemma = sqlc.arg('canonical_lemma')::text
   AND i.upos = sqlc.arg('upos')::text
   AND i.lexical_discriminator = sqlc.arg('lexical_discriminator')::text
   AND i.completed_at IS NULL
   AND i.removed_at IS NOT NULL
   AND i.removed_reason = sqlc.arg('removed_reason')::text;

-- name: GetStudyDayPlanByID :one
-- One learner's plan by its ID, so a presentation can find the entry's
-- identity before locking the word's progress row.
SELECT * FROM study_day_plan
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id')::uuid;

-- name: ListActiveStudyDayPlanNewWords :many
-- The word identities holding an active new-word entry in a language's plan for
-- one Study day, so a competing Checklist or Pre-screen entrance reserves them
-- while their entry is active (ADR 0193 §3, §10).
SELECT i.item_kind, i.canonical_lemma, i.upos, i.lexical_discriminator
  FROM study_day_plan p
  JOIN study_day_plan_item i ON i.owner_id = p.owner_id AND i.plan_id = p.id
 WHERE p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')::text
   AND p.study_day = sqlc.arg('study_day')::date
   AND i.kind = 'new-word'
   AND i.completed_at IS NULL AND i.removed_at IS NULL;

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

-- name: RemoveStatusStudyDayPlanProductionItems :execrows
-- Pausing removes today's unshown Production entries with reason status;
-- cards already shown remain active and answerable.
UPDATE study_day_plan_item i
   SET removed_at = COALESCE(i.removed_at, sqlc.arg('removed_at')::timestamptz),
       removed_reason = 'status'
  FROM study_day_plan p
 WHERE p.owner_id = i.owner_id AND p.id = i.plan_id
   AND p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')::text
   AND p.study_day = sqlc.arg('study_day')::date
   AND i.kind IN ('production-review', 'first-production')
   AND i.shown_at IS NULL AND i.completed_at IS NULL AND i.removed_at IS NULL;

-- name: RestoreStudyDayPlanItem :execrows
-- Restores one removed active plan entry, used when a status change or choice
-- undo makes it eligible again.
UPDATE study_day_plan_item
   SET removed_at = NULL, removed_reason = NULL
 WHERE owner_id = sqlc.arg('owner') AND plan_id = sqlc.arg('plan')::uuid AND id = sqlc.arg('item')::uuid
   AND removed_reason = sqlc.arg('reason')::text
   AND completed_at IS NULL;

-- name: RemoveStudyDayPlanItem :execrows
-- Removes one active incomplete plan entry with its reason, keeping its
-- position and writing no grade.
UPDATE study_day_plan_item
   SET removed_at = COALESCE(removed_at, sqlc.arg('removed_at')::timestamptz),
       removed_reason = sqlc.arg('reason')::text
 WHERE owner_id = sqlc.arg('owner') AND plan_id = sqlc.arg('plan')::uuid AND id = sqlc.arg('item')::uuid
   AND completed_at IS NULL AND removed_at IS NULL;

-- name: SetStudyDayPlanNoNewWordsToday :exec
-- Records the learner's No new words today choice on the plan for a Study day.
UPDATE study_day_plan
   SET no_new_words_today = sqlc.arg('no_new_words_today')::boolean
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id')::uuid;

-- name: UpdateStudyDayPlanItemPosition :execrows
-- Moves one active unshown non-review plan entry when the rest of the session
-- is re-spread; reviews, shown entries, completed entries and tombstones are
-- never renumbered.
UPDATE study_day_plan_item
   SET position = sqlc.arg('position')::bigint
 WHERE owner_id = sqlc.arg('owner') AND plan_id = sqlc.arg('plan')::uuid AND id = sqlc.arg('id')::uuid
   AND kind <> 'review' AND shown_at IS NULL AND completed_at IS NULL AND removed_at IS NULL;

-- name: RestoreRemovedStudyDayPlanItem :execrows
-- Restores one removed unshown plan entry in its place, used by a new-word
-- top-up when a candidate already has a removed row in the plan (ADR 0193 §6).
UPDATE study_day_plan_item
   SET removed_at = NULL, removed_reason = NULL
 WHERE owner_id = sqlc.arg('owner') AND plan_id = sqlc.arg('plan')::uuid AND id = sqlc.arg('item')::uuid
   AND shown_at IS NULL AND completed_at IS NULL AND removed_at IS NOT NULL;

-- name: SwapStudyDayPlanNewWordItem :execrows
-- Replaces a stale unshown new-word entry's identity in place, keeping its item
-- row, position and marks (ADR 0193 §6).
UPDATE study_day_plan_item
   SET item_kind = sqlc.arg('new_item_kind')::text,
       canonical_lemma = sqlc.arg('new_canonical_lemma')::text,
       upos = sqlc.arg('new_upos')::text,
       lexical_discriminator = sqlc.arg('new_lexical_discriminator')::text
 WHERE owner_id = sqlc.arg('owner') AND plan_id = sqlc.arg('plan')::uuid AND id = sqlc.arg('item')::uuid
   AND kind = 'new-word' AND shown_at IS NULL AND completed_at IS NULL AND removed_at IS NULL
   AND item_kind = sqlc.arg('old_item_kind')::text
   AND canonical_lemma = sqlc.arg('old_canonical_lemma')::text
   AND upos = sqlc.arg('old_upos')::text
   AND lexical_discriminator = sqlc.arg('old_lexical_discriminator')::text;

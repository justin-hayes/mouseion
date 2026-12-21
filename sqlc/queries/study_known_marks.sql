-- Marked known words (ADR 0206, spec #4320). A Marked known word is a word-only
-- study_discard row; its events are recorded in study_known_mark_event.

-- name: LockStudyKnownMarkScope :exec
-- Serializes the learner's Study actions and Undo checks in one language
-- (ADR 0206 §8): a mark, unmark, card mark, grade, Production grade, report,
-- discard, Restore, Undo or Production choice takes this transaction lock
-- before any row lock, so a known-mark or discard Undo's later-action check and
-- reversal see no later Study action in between, and bulk actions never wait on
-- each other's rows.
SELECT pg_advisory_xact_lock(hashtextextended('study_known_mark:' || sqlc.arg('owner')::text || ':' || sqlc.arg('language')::text, 0));

-- name: InsertStudyKnownMark :one
-- Holds a word as Marked known (ADR 0206 §11). An identity that already has a
-- held row (Discarded or Marked known) keeps it and returns no row. A card's
-- introduction mark saves its removed never-graded progress's material and
-- introduced time on the row so Undo restores them (ADR 0206 §10); both are
-- null when the mark removed no progress. disposition_at is the database's
-- write time under the Study action lock; discarded_at is the start of the
-- hold.
INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
                           discarded_at, disposition, disposition_at,
                           progress_material_id, progress_introduced_at)
VALUES (sqlc.arg('owner')::uuid, 'word', sqlc.arg('language')::text, sqlc.arg('canonical_lemma')::text,
        sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text,
        sqlc.arg('discarded_at')::timestamptz, 'marked_known', clock_timestamp(),
        sqlc.narg('progress_material_id')::uuid, sqlc.narg('progress_introduced_at')::timestamptz)
ON CONFLICT (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator) DO NOTHING
RETURNING *;

-- name: MarkStudyDiscardKnown :one
-- Marking a single Discarded word known replaces its Discard (ADR 0206 §6):
-- the row keeps discarded_at as the hold start and its saved progress, and
-- takes disposition marked_known at the database's write time under the Study
-- action lock. A row that is no longer a Discard returns no row.
UPDATE study_discard
   SET disposition = 'marked_known', disposition_at = clock_timestamp(), replaced_mark_at = NULL
 WHERE owner_id = sqlc.arg('owner')::uuid AND id = sqlc.arg('id')::uuid AND disposition = 'discarded'
RETURNING *;

-- name: InsertStudyKnownMarkEvent :one
-- Records one word's mark event in the action's batch (ADR 0206 §11), with the
-- Daily plan entries the mark removed and, for a mark that replaced a Discard,
-- the Discard's own disposition time, so Undo reverses exactly this mark.
-- recorded_at is stamped at write time under the Study action lock, not at
-- transaction start (now()), so a concurrent action that acquires the lock after
-- the mark is ordered after it for the Undo later-action check (ADR 0206 §8).
INSERT INTO study_known_mark_event (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator,
                                    action, replaced_discard, held_since, due_shift, occurred_at,
                                    removed_plan_item_ids, prior_disposition_at, recorded_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('batch_id')::uuid, sqlc.arg('language')::text,
        sqlc.arg('canonical_lemma')::text, sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text,
        'mark', sqlc.arg('replaced_discard')::boolean, sqlc.arg('held_since')::timestamptz, NULL, sqlc.arg('occurred_at')::timestamptz,
        sqlc.arg('removed_plan_item_ids')::uuid[], sqlc.narg('prior_disposition_at')::timestamptz, clock_timestamp())
RETURNING *;

-- name: DeleteStudyKnownMarkOfIdentity :one
-- Unmarks a word known: deletes its Marked known row, never a Discard row
-- (ADR 0206 §5, §6). A word that is not Marked known returns no row.
DELETE FROM study_discard
 WHERE owner_id = sqlc.arg('owner')::uuid AND item_kind = 'word' AND language = sqlc.arg('language')::text
   AND canonical_lemma = sqlc.arg('canonical_lemma')::text AND upos = sqlc.arg('upos')::text
   AND lexical_discriminator = sqlc.arg('lexical_discriminator')::text
   AND disposition = 'marked_known'
RETURNING *;

-- name: InsertStudyKnownUnmarkEvent :one
-- Records one word's unmark event in the action's batch (ADR 0206 §5, §11).
-- due_shift is the shift applied to a studied word's due date, null when the
-- word had no Study progress. The deleted row's disposition time and saved
-- introduction progress are kept so Undo puts the row back as it was.
-- recorded_at is stamped at write time under the Study action lock (ADR 0206 §8).
INSERT INTO study_known_mark_event (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator,
                                    action, replaced_discard, held_since, due_shift, occurred_at,
                                    prior_disposition_at, progress_material_id, progress_introduced_at, recorded_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('batch_id')::uuid, sqlc.arg('language')::text,
        sqlc.arg('canonical_lemma')::text, sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text,
        'unmark', false, sqlc.arg('held_since')::timestamptz, sqlc.narg('due_shift')::interval, sqlc.arg('occurred_at')::timestamptz,
        sqlc.arg('prior_disposition_at')::timestamptz, sqlc.narg('progress_material_id')::uuid, sqlc.narg('progress_introduced_at')::timestamptz, clock_timestamp())
RETURNING *;

-- name: GetLatestStudyKnownMarkOccurredAt :one
-- The time of the word's latest mark event (ADR 0207 §3, §4). A Discard's
-- Undo reads it so it restores only the plan entries that Discard itself
-- removed after the mark, never an earlier Discard's tombstones the mark kept
-- removed. A word with no mark event returns no row.
SELECT occurred_at FROM study_known_mark_event
 WHERE owner_id = sqlc.arg('owner')::uuid AND language = sqlc.arg('language')::text
   AND canonical_lemma = sqlc.arg('canonical_lemma')::text AND upos = sqlc.arg('upos')::text
   AND lexical_discriminator = sqlc.arg('lexical_discriminator')::text
   AND action = 'mark'
 ORDER BY occurred_at DESC, id DESC
 LIMIT 1;

-- name: ListStudyKnownMarkEventsByBatch :many
-- The events of one Mark or Unmark batch, oldest first, for the Undo offer and
-- Undo itself (ADR 0206 §8, §11). A batch that is missing or another learner's
-- returns no rows.
SELECT * FROM study_known_mark_event
 WHERE owner_id = sqlc.arg('owner')::uuid AND batch_id = sqlc.arg('batch_id')::uuid
 ORDER BY occurred_at, id;

-- name: DeleteStudyKnownMarkEventsByBatch :execrows
-- Undo deletes the batch's events as Discard's Undo deletes the discard (ADR
-- 0206 §8, §11), so an undone action no longer counts as a later Study action.
DELETE FROM study_known_mark_event
 WHERE owner_id = sqlc.arg('owner')::uuid AND batch_id = sqlc.arg('batch_id')::uuid;

-- name: RestoreStudyDiscardFromKnownMark :execrows
-- Undo of a mark that replaced a Discard puts the row back to Discarded with
-- the Discard's own disposition time, keeping discarded_at and its saved
-- progress (ADR 0206 §6, §8). A row that is no longer Marked known is left as
-- it stands and counts zero rows.
UPDATE study_discard
   SET disposition = 'discarded', disposition_at = sqlc.arg('disposition_at')::timestamptz
 WHERE owner_id = sqlc.arg('owner')::uuid AND item_kind = 'word' AND language = sqlc.arg('language')::text
   AND canonical_lemma = sqlc.arg('canonical_lemma')::text AND upos = sqlc.arg('upos')::text
   AND lexical_discriminator = sqlc.arg('lexical_discriminator')::text
   AND disposition = 'marked_known';

-- name: ReinsertStudyKnownMark :execrows
-- Undo of an unmark puts the Marked known row back as the unmark found it: its
-- hold start, its own disposition time and its saved introduction progress
-- (ADR 0206 §5, §8). Saved progress whose material is gone is not kept, as
-- the row could not name it. An identity held again since counts zero rows.
INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
                           discarded_at, disposition, disposition_at, progress_material_id, progress_introduced_at)
SELECT sqlc.arg('owner')::uuid, 'word', sqlc.arg('language')::text, sqlc.arg('canonical_lemma')::text,
       sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text,
       sqlc.arg('held_since')::timestamptz, 'marked_known', sqlc.arg('disposition_at')::timestamptz,
       m.id, CASE WHEN m.id IS NOT NULL THEN sqlc.narg('progress_introduced_at')::timestamptz END
  FROM (SELECT 1) AS one
  LEFT JOIN study_material m
    ON m.owner_id = sqlc.arg('owner')::uuid AND m.id = sqlc.narg('progress_material_id')::uuid AND m.item_kind = 'word'
ON CONFLICT (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator) DO NOTHING;

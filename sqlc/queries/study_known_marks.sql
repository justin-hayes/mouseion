-- Marked known words (ADR 0206, spec #4320). A Marked known word is a word-only
-- study_discard row; its events are recorded in study_known_mark_event.

-- name: InsertStudyKnownMark :one
-- Holds a word as Marked known (ADR 0206 §11). An identity that already has a
-- held row (Discarded or Marked known) keeps it and returns no row. A card's
-- introduction mark saves its removed never-graded progress's material and
-- introduced time on the row so Undo restores it (ADR 0206 §10); both are
-- null when the mark removed no progress.
INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
                           discarded_at, disposition, disposition_at,
                           progress_material_id, progress_introduced_at)
VALUES (sqlc.arg('owner')::uuid, 'word', sqlc.arg('language')::text, sqlc.arg('canonical_lemma')::text,
        sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text,
        sqlc.arg('discarded_at')::timestamptz, 'marked_known', sqlc.arg('disposition_at')::timestamptz,
        sqlc.narg('progress_material_id')::uuid, sqlc.narg('progress_introduced_at')::timestamptz)
ON CONFLICT (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator) DO NOTHING
RETURNING *;

-- name: MarkStudyDiscardKnown :one
-- Marking a single Discarded word known replaces its Discard (ADR 0206 §6):
-- the row keeps discarded_at as the hold start and its saved progress, and
-- takes disposition marked_known at the action's time.
UPDATE study_discard
   SET disposition = 'marked_known', disposition_at = sqlc.arg('disposition_at')::timestamptz
 WHERE owner_id = sqlc.arg('owner') AND item_kind = 'word' AND language = sqlc.arg('language')::text
   AND canonical_lemma = sqlc.arg('canonical_lemma')::text AND upos = sqlc.arg('upos')::text
   AND lexical_discriminator = sqlc.arg('lexical_discriminator')::text
   AND disposition = 'discarded'
RETURNING *;

-- name: InsertStudyKnownMarkEvent :one
-- Records one word's mark event in the action's batch (ADR 0206 §11).
INSERT INTO study_known_mark_event (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator,
                                    action, replaced_discard, held_since, due_shift, occurred_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('batch_id')::uuid, sqlc.arg('language')::text,
        sqlc.arg('canonical_lemma')::text, sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text,
        'mark', sqlc.arg('replaced_discard')::boolean, sqlc.arg('held_since')::timestamptz, NULL, sqlc.arg('occurred_at')::timestamptz)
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
-- word had no Study progress.
INSERT INTO study_known_mark_event (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator,
                                    action, replaced_discard, held_since, due_shift, occurred_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('batch_id')::uuid, sqlc.arg('language')::text,
        sqlc.arg('canonical_lemma')::text, sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text,
        'unmark', false, sqlc.arg('held_since')::timestamptz, sqlc.narg('due_shift')::interval, sqlc.arg('occurred_at')::timestamptz)
RETURNING *;

-- name: ListStudyKnownMarkEventsByBatch :many
-- The events of one Mark or Unmark batch, oldest first, for the Undo offer and
-- Undo itself (ADR 0206 §8, §11). A batch that is missing or another learner's
-- returns no rows.
SELECT * FROM study_known_mark_event
 WHERE owner_id = sqlc.arg('owner')::uuid AND batch_id = sqlc.arg('batch_id')::uuid
 ORDER BY occurred_at, id;

-- name: LockStudyKnownMarkEventsByBatch :many
-- The events of one batch, locked so Undo reverses them in the transaction that
-- checks no later Study action followed (ADR 0206 §8).
SELECT * FROM study_known_mark_event
 WHERE owner_id = sqlc.arg('owner')::uuid AND batch_id = sqlc.arg('batch_id')::uuid
 ORDER BY occurred_at, id
 FOR UPDATE;

-- name: DeleteStudyKnownMarkEventsByBatch :execrows
-- Undo deletes the batch's events as Discard's Undo deletes the discard (ADR
-- 0206 §8, §11).
DELETE FROM study_known_mark_event
 WHERE owner_id = sqlc.arg('owner')::uuid AND batch_id = sqlc.arg('batch_id')::uuid;

-- name: RestoreStudyDiscardFromKnownMark :exec
-- Undo of a mark that replaced a Discard puts the row back to Discarded with
-- the mark's held_since as when it took that disposition, keeping discarded_at
-- and its saved progress (ADR 0206 §6, §8).
UPDATE study_discard
   SET disposition = 'discarded', disposition_at = sqlc.arg('disposition_at')::timestamptz
 WHERE owner_id = sqlc.arg('owner')::uuid AND item_kind = 'word' AND language = sqlc.arg('language')::text
   AND canonical_lemma = sqlc.arg('canonical_lemma')::text AND upos = sqlc.arg('upos')::text
   AND lexical_discriminator = sqlc.arg('lexical_discriminator')::text
   AND disposition = 'marked_known';

-- name: ReinsertStudyKnownMark :exec
-- Undo of an unmark puts the Marked known row back with its held_since as the
-- start of the hold and the disposition time (ADR 0206 §5, §8). An identity
-- already held keeps its held row.
INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
                           discarded_at, disposition, disposition_at)
VALUES (sqlc.arg('owner')::uuid, 'word', sqlc.arg('language')::text, sqlc.arg('canonical_lemma')::text,
        sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text,
        sqlc.arg('held_since')::timestamptz, 'marked_known', sqlc.arg('held_since')::timestamptz)
ON CONFLICT (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator) DO NOTHING;

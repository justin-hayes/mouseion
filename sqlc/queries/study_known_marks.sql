-- Marked known words (ADR 0206, spec #4320). A Marked known word is a word-only
-- study_discard row; its events are recorded in study_known_mark_event.

-- name: InsertStudyKnownMark :one
-- Holds a word as Marked known (ADR 0206 §11). An identity that already has a
-- held row (Discarded or Marked known) keeps it and returns no row.
INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
                           discarded_at, disposition, disposition_at)
VALUES (sqlc.arg('owner')::uuid, 'word', sqlc.arg('language')::text, sqlc.arg('canonical_lemma')::text,
        sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text,
        sqlc.arg('discarded_at')::timestamptz, 'marked_known', now())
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

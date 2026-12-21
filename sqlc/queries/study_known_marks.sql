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

-- name: InsertStudyKnownMarkEvent :one
-- Records one word's mark event in the action's batch (ADR 0206 §11).
INSERT INTO study_known_mark_event (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator,
                                    action, replaced_discard, held_since, due_shift, occurred_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('batch_id')::uuid, sqlc.arg('language')::text,
        sqlc.arg('canonical_lemma')::text, sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text,
        'mark', false, sqlc.arg('held_since')::timestamptz, NULL, sqlc.arg('occurred_at')::timestamptz)
RETURNING *;

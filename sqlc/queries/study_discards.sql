-- Study discards (ADR 0146, spec #3000): a learner's answer that Study never
-- offers an item. See migration 000106.

-- name: InsertStudyDiscard :one
-- Records the discard of an item. Discarding an item already discarded keeps
-- the discard that stands.
INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
                           progress_material_id, progress_introduced_at, discarded_at, disposition, disposition_at)
VALUES (sqlc.arg('owner'), sqlc.arg('item_kind')::text, sqlc.arg('language')::text, sqlc.arg('canonical_lemma')::text,
        sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text,
        sqlc.narg('progress_material_id')::uuid, sqlc.narg('progress_introduced_at')::timestamptz, sqlc.arg('discarded_at')::timestamptz,
        'discarded', clock_timestamp())
ON CONFLICT (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator)
DO UPDATE SET discarded_at = study_discard.discarded_at
RETURNING *;

-- name: GetStudyDiscard :one
-- The learner's Discard row, never a Marked known row (ADR 0206 §11).
SELECT * FROM study_discard
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND disposition = 'discarded';

-- name: GetStudyDiscardOfMaterial :one
-- The discard that removed the never-graded progress introduced with the
-- material, so a repeated tap finds it after the progress is gone.
SELECT * FROM study_discard
 WHERE owner_id = sqlc.arg('owner') AND progress_material_id = sqlc.arg('material') AND disposition = 'discarded';

-- name: DeleteStudyDiscard :one
-- Deletes a Discard row, never a Marked known one (ADR 0206 §6, §11), and
-- returns the row deleted, so a Restore or Undo acts only on the Discard that
-- stood when it ran. A row that is no longer a Discard returns no row.
DELETE FROM study_discard
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND disposition = 'discarded'
RETURNING *;

-- name: ReplaceStudyKnownMarkWithDiscard :one
-- Discarding a Marked known word replaces its mark (ADR 0206 §6): the row
-- keeps discarded_at as the hold start and its saved progress, takes
-- disposition discarded at the database's write time under the Study action
-- lock, and keeps the mark's own disposition time in replaced_mark_at so the
-- Discard's Undo turns it back.
UPDATE study_discard
   SET disposition = 'discarded', disposition_at = clock_timestamp(), replaced_mark_at = disposition_at
 WHERE owner_id = sqlc.arg('owner')::uuid AND id = sqlc.arg('id')::uuid AND disposition = 'marked_known'
RETURNING *;

-- name: RestoreStudyKnownMarkFromDiscard :execrows
-- Undo of a Discard that replaced a Marked known row turns the row back to
-- Marked known with the mark's own disposition time (ADR 0206 §6, §8).
UPDATE study_discard
   SET disposition = 'marked_known', disposition_at = replaced_mark_at, replaced_mark_at = NULL
 WHERE owner_id = sqlc.arg('owner')::uuid AND id = sqlc.arg('id')::uuid AND disposition = 'discarded'
   AND replaced_mark_at IS NOT NULL;

-- name: ListStudyDiscards :many
-- Every held row in the language, both Discards and Marked known rows, oldest
-- first. Callers that mean Discarded filter with domain.StudyDiscardsOnly.
SELECT * FROM study_discard
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')
 ORDER BY discarded_at, id;

-- name: LockStudyProgressOfIdentity :one
-- The Study progress an item keeps while it is discarded, locked so restoring
-- the item moves its due time without racing a grade.
SELECT * FROM study_progress
 WHERE owner_id = sqlc.arg('owner') AND item_kind = sqlc.arg('item_kind')::text AND language = sqlc.arg('language')::text
   AND canonical_lemma = sqlc.arg('canonical_lemma')::text AND upos = sqlc.arg('upos')::text
   AND lexical_discriminator = sqlc.arg('lexical_discriminator')::text
 FOR UPDATE;

-- name: LockStudyDiscard :one
SELECT * FROM study_discard
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND disposition = 'discarded'
 FOR UPDATE;

-- name: LockStudyDiscardOfIdentity :one
-- The item's held row, whichever disposition it has (ADR 0206 §6, §11): a
-- repeat Discard returns it, and a Marked known one is replaced.
SELECT * FROM study_discard
 WHERE owner_id = sqlc.arg('owner') AND item_kind = sqlc.arg('item_kind')::text AND language = sqlc.arg('language')::text
   AND canonical_lemma = sqlc.arg('canonical_lemma')::text AND upos = sqlc.arg('upos')::text
   AND lexical_discriminator = sqlc.arg('lexical_discriminator')::text
 FOR UPDATE;

-- name: RestoreDiscardedStudyWord :one
-- Undo of a discard that removed a never-graded word's progress: the word
-- returns to its batch from the ready, current material it was introduced
-- with, new, introduced and due as it was. A word already in study, held by an
-- open Wrong-word report, or whose material is not ready and current, returns
-- no row.
INSERT INTO study_progress (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, material_id, introduced_at, learned_meaning,
                            learned_sense_ids, learned_entry_ids, learned_dictionary_pin, state, due)
SELECT m.owner_id, m.item_kind, m.language, m.canonical_lemma, m.upos, m.lexical_discriminator, m.id, sqlc.arg('introduced_at')::timestamptz, m.gloss,
       m.cited_sense_ids, m.cited_entry_ids, m.dictionary_pin, 'new', sqlc.arg('introduced_at')::timestamptz
  FROM study_material m
 WHERE m.owner_id = sqlc.arg('owner') AND m.id = sqlc.arg('material')
   AND m.state = 'ready' AND m.superseded_at IS NULL
   AND NOT EXISTS (SELECT 1 FROM study_report r
                    WHERE r.owner_id = m.owner_id AND r.item_kind = m.item_kind AND r.language = m.language AND r.canonical_lemma = m.canonical_lemma
                      AND r.upos = m.upos AND r.lexical_discriminator = m.lexical_discriminator
                      AND r.kind = 'wrong_word' AND r.ended_at IS NULL)
ON CONFLICT (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator) DO NOTHING
RETURNING *;

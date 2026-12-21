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
        'discarded', now())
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

-- name: DeleteStudyDiscard :execrows
DELETE FROM study_discard
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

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
-- The item's held row, whichever disposition it has (ADR 0206 §6, §11):
-- Discard ignores a held item, including a Marked known one.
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

-- Study discards (ADR 0146, spec #3000): a learner's answer that Study never
-- offers an item. See migration 000106.

-- name: InsertStudyDiscard :one
-- Records the discard of an item. Discarding an item already discarded keeps
-- the discard that stands.
INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
                           progress_material_id, progress_introduced_at, discarded_at)
VALUES (sqlc.arg('owner'), sqlc.arg('item_kind')::text, sqlc.arg('language')::text, sqlc.arg('canonical_lemma')::text,
        sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text,
        sqlc.narg('progress_material_id')::uuid, sqlc.narg('progress_introduced_at')::timestamptz, sqlc.arg('discarded_at')::timestamptz)
ON CONFLICT (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator)
DO UPDATE SET discarded_at = study_discard.discarded_at
RETURNING *;

-- name: GetStudyDiscard :one
SELECT * FROM study_discard
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: GetStudyDiscardOfMaterial :one
-- The discard that removed the never-graded progress introduced with the
-- material, so a repeated tap finds it after the progress is gone.
SELECT * FROM study_discard
 WHERE owner_id = sqlc.arg('owner') AND progress_material_id = sqlc.arg('material');

-- name: DeleteStudyDiscard :execrows
DELETE FROM study_discard
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: ListStudyDiscards :many
SELECT * FROM study_discard
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')
 ORDER BY discarded_at, id;

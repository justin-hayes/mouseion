-- Study status per study language (ADR 0145, spec #2958).

-- name: ListStudyLanguageStatuses :many
-- Every status the learner has chosen; a language with no row is Acquiring.
SELECT language::text AS language, status::text AS status
  FROM study_language_setting
 WHERE owner_id = sqlc.arg('owner');

-- name: UpsertStudyLanguageStatus :exec
INSERT INTO study_language_setting (owner_id, language, status, updated_at)
VALUES (sqlc.arg('owner'), sqlc.arg('language')::text, sqlc.arg('status')::text, sqlc.arg('updated_at'))
ON CONFLICT (owner_id, language)
DO UPDATE SET status = EXCLUDED.status, updated_at = EXCLUDED.updated_at;

-- name: ListStudyLanguagePriorities :many
-- Every position the learner has placed; a language with none is not placed.
SELECT language::text AS language, priority_position::int AS priority_position
  FROM study_language_setting
 WHERE owner_id = sqlc.arg('owner')
   AND priority_position IS NOT NULL;

-- name: UpsertStudyLanguagePriority :exec
-- Records one position. A language with no row gets one with the Acquiring
-- status; an existing row keeps its status.
INSERT INTO study_language_setting (owner_id, language, status, priority_position, updated_at)
VALUES (sqlc.arg('owner'), sqlc.arg('language')::text, 'acquiring', sqlc.arg('position')::int, sqlc.arg('updated_at'))
ON CONFLICT (owner_id, language)
DO UPDATE SET priority_position = EXCLUDED.priority_position, updated_at = EXCLUDED.updated_at;

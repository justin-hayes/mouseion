-- Study status per study language (ADR 0145, spec #2958).

-- name: LockStudySetting :exec
-- Serializes first-plan creation with New words a day and Study status writes
-- for one learner and language, even before a setting row exists. The
-- transaction-scoped advisory lock releases with the transaction (salt 473).
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg('lock_key')::text, 473));

-- name: ListStudyLanguageStatuses :many
-- Every status the learner has chosen; a language with no row is Acquiring.
SELECT language::text AS language, status::text AS status
  FROM study_language_setting
 WHERE owner_id = sqlc.arg('owner');

-- name: LockStudyLanguageSettingStatus :one
-- Locks the language's setting row before a status change, so concurrent
-- changes serialize and read the previous status; no row means Acquiring.
SELECT status::text AS status
  FROM study_language_setting
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')::text
 FOR UPDATE;

-- name: UpsertStudyLanguageStatus :exec
INSERT INTO study_language_setting (owner_id, language, status, updated_at)
VALUES (sqlc.arg('owner'), sqlc.arg('language')::text, sqlc.arg('status')::text, sqlc.arg('updated_at'))
ON CONFLICT (owner_id, language)
DO UPDATE SET status = EXCLUDED.status, updated_at = EXCLUDED.updated_at;

-- name: GetStudyNewWordsPerDay :one
-- The language's New words a day setting; NULL reads as the default 10. No row
-- means the caller uses the default too.
SELECT COALESCE(new_words_per_day, 10)::int AS new_words_per_day
  FROM study_language_setting
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')::text;

-- name: UpsertStudyNewWordsPerDay :exec
-- Records the language's New words a day setting. A language with no row gets
-- one with the Acquiring status; an existing row keeps its status.
INSERT INTO study_language_setting (owner_id, language, status, new_words_per_day, updated_at)
VALUES (sqlc.arg('owner'), sqlc.arg('language')::text, 'acquiring', sqlc.arg('new_words_per_day')::int, sqlc.arg('updated_at'))
ON CONFLICT (owner_id, language)
DO UPDATE SET new_words_per_day = EXCLUDED.new_words_per_day, updated_at = EXCLUDED.updated_at;

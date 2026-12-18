-- Core persistence queries: users, sessions, supported languages, analysis
-- jobs, catalogue sync, source materials, artifacts, corpora, vocabulary
-- states, example/curated sentences, and processing history.

-- name: HasUsers :one
SELECT EXISTS(SELECT 1 FROM users);

-- name: CreateUser :one
INSERT INTO users(username) VALUES ($1)
RETURNING id::text, username, created_at;

-- name: CreateUserWithPassword :one
INSERT INTO users(username, password_hash) VALUES ($1, $2)
RETURNING id::text, username, created_at;

-- name: CreateFirstUserAndSession :one
INSERT INTO users(username, password_hash) VALUES ($1, $2)
RETURNING id::text, username, created_at;

-- name: InsertSession :exec
INSERT INTO sessions(user_id, token_hash, expires_at) VALUES ($1, $2, $3);

-- name: GetUserByUsername :one
SELECT id::text, username, created_at, COALESCE(password_hash, '') AS password_hash
FROM users WHERE username = $1;

-- name: GetUserByID :one
SELECT id::text, username, created_at FROM users WHERE id = $1;

-- name: GetStoredActiveStudyLanguage :one
SELECT active_study_language FROM users WHERE id = $1;

-- name: SetActiveStudyLanguage :execrows
UPDATE users SET active_study_language = $2 WHERE id = $1;

-- name: GetOnboardingEreaderStepSkipped :one
SELECT (ereader_step_skipped_at IS NOT NULL)::boolean AS skipped FROM users WHERE id = $1;

-- name: SkipOnboardingEreaderStep :execrows
UPDATE users SET ereader_step_skipped_at = COALESCE(ereader_step_skipped_at, $2) WHERE id = $1;

-- name: SetUserPassword :execrows
UPDATE users SET password_hash = $2 WHERE id = $1;

-- name: MostRecentlyActivatedStudyLanguage :one
-- The most recently created Book with a chosen language. No Book is ever
-- restored (ADR 0167), so creation time stands in for the retired membership
-- activation time.
SELECT b.language_tag
FROM books b
WHERE b.owner_id = $1 AND b.language_tag <> ''
ORDER BY b.created_at DESC, b.updated_at DESC, b.id DESC
LIMIT 1;

-- name: GetSession :one
SELECT u.id::text, u.username, u.created_at, s.expires_at
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1 AND s.expires_at > now();

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = $1;

-- name: PutSupportedLanguage :one
INSERT INTO supported_languages(language, display_name) VALUES ($1, $2)
ON CONFLICT(language) DO UPDATE SET display_name = excluded.display_name
RETURNING language, display_name, created_at;

-- name: PutSupportedLanguageOrIgnore :exec
INSERT INTO supported_languages(language, display_name) VALUES ($1, $1)
ON CONFLICT(language) DO NOTHING;

-- name: ListSupportedLanguages :many
SELECT language, display_name, created_at FROM supported_languages ORDER BY display_name, language;

-- name: ListAnalysisJobs :many
SELECT j.river_job_id,
       j.display_number,
       j.owner_id::text,
       j.source_material_id::text,
       j.content_hash,
       (COALESCE(j.corpus_id::text, ''))::text AS corpus_id,
       (COALESCE(j.analysis_run_id::text, ''))::text AS analysis_run_id,
       (COALESCE(sm.book_id::text, ''))::text AS book_id,
       COALESCE(b.title, sm.title, '') AS book_title,
       (CASE
          WHEN r.state = 'completed'
               AND attempt.state IN ('queued', 'running') THEN 'running'
          WHEN r.state = 'completed' AND attempt.state IS NOT NULL THEN attempt.state
          ELSE COALESCE(r.state, '')
        END)::text AS analysis_state,
       (CASE
          WHEN r.state = 'completed' AND attempt.state IS NOT NULL THEN 'finalize'
          ELSE 'analysis'
        END)::text AS analysis_stage,
       (COALESCE(r.failure_code, attempt.failure_code, ''))::text AS failure_code,
       j.progress,
       j.created_at,
       j.updated_at,
       (COALESCE(attempt.attempt_number, r.attempt_count, 0))::int AS attempt,
       attempt.finalized_at AS attempt_finalized_at,
       r.completed_at AS run_completed_at
FROM analysis_jobs j
LEFT JOIN source_materials sm ON sm.owner_id = j.owner_id AND sm.id = j.source_material_id
LEFT JOIN books b ON b.owner_id = sm.owner_id AND b.id = sm.book_id
LEFT JOIN analysis_runs r ON r.owner_id = j.owner_id AND r.id = j.analysis_run_id
LEFT JOIN LATERAL (
    SELECT state, failure_code, attempt_number, finalized_at
    FROM analysis_run_attempts
    WHERE run_id = r.id
    ORDER BY attempt_number DESC
    LIMIT 1
) attempt ON true
WHERE j.owner_id = $1
ORDER BY j.created_at DESC, j.river_job_id DESC
LIMIT 100;

-- name: PutSourceMaterial :one
INSERT INTO source_materials(owner_id, language, source_identifier, title, media_type, content_hash, content_object_key, full_text)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT(owner_id, source_identifier) DO UPDATE SET
  language = excluded.language, title = excluded.title, media_type = excluded.media_type
RETURNING id::text;

-- name: GetSourceMaterial :one
-- The choice between a revision's content and the material's own content is a
-- choice between the revision's reference/bytes and the material's, not a
-- per-column COALESCE (a revision may hold only its reference).
SELECT s.id::text,
       s.owner_id::text,
       s.language,
       s.source_identifier,
       s.title,
       s.media_type,
       (CASE WHEN r.digest_version = 1 THEN r.content_digest ELSE s.content_hash END)::text AS content_hash,
       (COALESCE(r.content_digest, ''))::text AS content_digest,
       (CASE WHEN r.revision_id IS NOT NULL THEN COALESCE(r.content_object_key, '') ELSE COALESCE(s.content_object_key, '') END)::text AS content_object_key,
       CASE WHEN r.revision_id IS NOT NULL THEN r.content ELSE s.content END::bytea AS content,
       COALESCE(r.full_text, s.full_text) AS full_text,
       (COALESCE(r.revision_id::text, ''))::text AS content_revision_id,
       COALESCE(r.digest_version, 0) AS digest_version,
       s.created_at
FROM source_materials s
LEFT JOIN source_content_revisions r ON r.owner_id = s.owner_id AND r.revision_id = s.current_content_revision_id
WHERE s.owner_id = $1 AND s.id = $2;

-- name: FindSourceMaterialForAcquisition :one
SELECT s.id::text,
       s.owner_id::text,
       s.language,
       s.source_identifier,
       s.title,
       s.media_type,
       (CASE WHEN r.digest_version = 1 THEN r.content_digest ELSE s.content_hash END)::text AS content_hash,
       (COALESCE(r.content_digest, ''))::text AS content_digest,
       (CASE WHEN r.revision_id IS NOT NULL THEN COALESCE(r.content_object_key, '') ELSE COALESCE(s.content_object_key, '') END)::text AS content_object_key,
       CASE WHEN r.revision_id IS NOT NULL THEN r.content ELSE s.content END::bytea AS content,
       COALESCE(r.full_text, s.full_text) AS full_text,
       (COALESCE(r.revision_id::text, ''))::text AS content_revision_id,
       COALESCE(r.digest_version, 0) AS digest_version,
       s.created_at
FROM source_materials s
LEFT JOIN source_content_revisions r ON r.owner_id = s.owner_id AND r.revision_id = s.current_content_revision_id
WHERE s.owner_id = $1 AND ((s.source_identifier = sqlc.arg('source_identifier') AND CASE WHEN r.digest_version = 1 THEN r.content_digest ELSE s.content_hash END = sqlc.arg('content_hash')::text) OR r.content_digest = sqlc.arg('content_hash')::text OR s.content_hash = sqlc.arg('content_hash')::text)
ORDER BY (s.source_identifier = sqlc.arg('source_identifier')) DESC, s.created_at, s.id
LIMIT 1;

-- name: PutNormalizedCorpusArtifact :exec
INSERT INTO normalized_corpus_artifacts(content_hash, language, schema_version, normalization_profile, normalization_version, analyzer_name, analyzer_version)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT(content_hash) DO NOTHING;

-- name: PutSharedLemma :exec
INSERT INTO shared_lemmas(content_hash, language, canonical_lemma, upos, morphology, frequency)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT(content_hash, canonical_lemma, upos, morphology) DO UPDATE SET frequency = excluded.frequency;

-- name: GetNormalizedCorpusArtifact :one
SELECT content_hash, language, schema_version, normalization_profile, normalization_version, analyzer_name, analyzer_version, created_at
FROM normalized_corpus_artifacts WHERE content_hash = $1;

-- name: ListSharedLemmas :many
SELECT content_hash, language, canonical_lemma, upos, morphology, frequency
FROM shared_lemmas WHERE content_hash = $1 ORDER BY id;

-- name: GetCorpus :one
SELECT id::text,
       owner_id::text,
       source_material_id::text,
       artifact_hash,
       (COALESCE(analysis_run_id::text, ''))::text AS analysis_run_id,
       status,
       analyzable_token_count,
       distinct_lemma_count,
       sentence_count,
       normalized_token_count,
       empty_sentence_count,
       median_sentence_token_count,
       p90_sentence_token_count,
       long_sentence_count,
       created_at
FROM corpora WHERE owner_id = $1 AND id = $2;

-- name: LatestCorpusForSource :one
SELECT id::text, owner_id::text, source_material_id::text, artifact_hash, status, created_at
FROM corpora WHERE owner_id = $1 AND source_material_id = $2 ORDER BY created_at DESC LIMIT 1;

-- name: PutCorpus :one
INSERT INTO corpora(owner_id, source_material_id, artifact_hash) VALUES ($1, $2, $3)
RETURNING id::text, owner_id::text, source_material_id::text, artifact_hash, status, created_at;

-- name: UpdateCorpusArtifactHash :exec
UPDATE corpora SET artifact_hash = $3 WHERE owner_id = $1 AND id = $2;

-- name: ListStudyProgressLanguages :many
-- The languages the learner has Study progress in, whether or not a Book of the
-- language is still in My Books.
WITH progress_languages AS (
  SELECT DISTINCT language FROM study_progress WHERE owner_id = $1 AND language <> ''
)
SELECT k.language, (COALESCE(NULLIF(n.display_name, ''), k.language))::text AS display_name
FROM progress_languages k
LEFT JOIN supported_languages n ON n.language = k.language
ORDER BY COALESCE(NULLIF(n.display_name, ''), k.language), k.language;

-- name: PutExampleSentence :one
INSERT INTO example_sentences(owner_id, corpus_id, sentence_key, sentence_text, source_location)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT(owner_id, corpus_id, sentence_key) DO UPDATE SET
  sentence_text = excluded.sentence_text, source_location = excluded.source_location
RETURNING id, owner_id, corpus_id, sentence_key, sentence_text, source_location, created_at;

-- name: CorpusOwned :one
SELECT EXISTS(SELECT 1 FROM corpora WHERE owner_id = $1 AND id = $2);

-- name: DeleteSelectedSentences :exec
DELETE FROM example_sentences WHERE owner_id = $1 AND corpus_id = $2 AND language = $3 AND canonical_lemma = $4 AND upos = $5;

-- name: InsertSelectedSentence :exec
INSERT INTO example_sentences(owner_id, corpus_id, sentence_key, sentence_text, source_location, language, canonical_lemma, upos, selection_rank, selection_score, selection_reasons, is_chosen)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: PutCuratedSentence :one
INSERT INTO curated_sentences(owner_id, example_sentence_id, language, canonical_lemma, upos, notes)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT(owner_id, language, canonical_lemma, upos) DO UPDATE SET
  example_sentence_id = excluded.example_sentence_id, notes = excluded.notes
RETURNING id::text, owner_id::text, example_sentence_id::text, language, canonical_lemma, upos, notes, created_at;

-- name: CuratedSentenceExists :one
SELECT EXISTS(SELECT 1 FROM example_sentences WHERE id = $1 AND owner_id = $2 AND language = $3 AND canonical_lemma = $4 AND upos = $5);

-- name: UpdateExampleSentenceText :exec
UPDATE example_sentences SET sentence_text = $1 WHERE id = $2 AND owner_id = $3;

-- name: UpsertCuratedSentence :one
INSERT INTO curated_sentences(owner_id, example_sentence_id, language, canonical_lemma, upos, notes)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT(owner_id, language, canonical_lemma, upos) DO UPDATE SET
  example_sentence_id = excluded.example_sentence_id, notes = excluded.notes, created_at = now()
RETURNING id::text, owner_id::text, example_sentence_id::text, language, canonical_lemma, upos, notes, created_at;

-- name: InsertProcessingHistory :exec
INSERT INTO processing_history(owner_id, corpus_id, operation, status, details, completed_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: InsertProcessingHistoryWithoutCorpus :exec
INSERT INTO processing_history(owner_id, operation, status, details, completed_at)
VALUES ($1, $2, $3, $4, $5);

-- name: PutProcessingHistory :one
INSERT INTO processing_history(owner_id, corpus_id, operation, status, details, completed_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id::text, owner_id::text, (COALESCE(corpus_id::text, ''))::text AS corpus_id, operation, status, details, started_at, completed_at;

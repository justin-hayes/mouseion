-- Analysis run submission, status and control (#3781). The analysis service
-- owns the transaction and the River enqueue; persistence owns every statement
-- that writes or reads the run, its attempts and its processing history.

-- name: LockAnalysisBook :one
-- The submission's optional Book row lock, shared with current-reading
-- transitions, so admission and the run write linearize with a concurrent
-- start.
SELECT id::text FROM books
WHERE owner_id = sqlc.arg(owner_id)::uuid AND id = sqlc.arg(book_id)::uuid
FOR UPDATE;

-- name: AnalysisSubmissionInputs :one
-- The immutable source fields a submission turns into River job arguments,
-- including the digest the run is identified by.
SELECT s.owner_id::text AS owner_id,
       s.id::text AS source_material_id,
       s.language,
       s.source_identifier,
       s.title,
       COALESCE(r.revision_id::text, '')::text AS content_revision_id,
       COALESCE(CASE WHEN r.digest_version = 1 THEN r.content_digest END, s.content_hash)::text AS content_hash,
       COALESCE(s.current_snapshot_id::text, '')::text AS snapshot_id,
       s.media_type,
       COALESCE(s.book_id::text, '')::text AS book_id
FROM source_materials s
LEFT JOIN source_content_revisions r
  ON r.owner_id = s.owner_id AND r.source_material_id = s.id AND r.revision_id = s.current_content_revision_id
WHERE s.owner_id = sqlc.arg(owner_id)::uuid AND s.id = sqlc.arg(source_material_id)::uuid;

-- name: AnalysisRunForSubmission :one
-- The newest run for the requested immutable identity, locked for the
-- submission that may resume or requeue it.
SELECT id::text AS run_id, state
FROM analysis_runs
WHERE owner_id = sqlc.arg(owner_id)::uuid
  AND content_revision_id = sqlc.arg(content_revision_id)::uuid
  AND snapshot_id = sqlc.arg(snapshot_id)::uuid
  AND analyzer_name = sqlc.arg(analyzer_name)::text
  AND analyzer_version = sqlc.arg(analyzer_version)::text
  AND config_identity = sqlc.arg(config_identity)::text
ORDER BY created_at DESC, id DESC
LIMIT 1
FOR UPDATE;

-- name: AnalysisRunHandle :one
-- The status handle a run was created with.
SELECT river_job_id, display_number
FROM analysis_jobs
WHERE owner_id = sqlc.arg(owner_id)::uuid AND analysis_run_id = sqlc.arg(analysis_run_id)::uuid;

-- name: AnalysisRunStateForUpdate :one
-- The run state under the row lock cancellation, retry and reconciliation
-- share.
SELECT state
FROM analysis_runs
WHERE owner_id = sqlc.arg(owner_id)::uuid AND id = sqlc.arg(run_id)::uuid
FOR UPDATE;

-- name: AnalysisRunState :one
-- The durable state status reports for a run.
SELECT state, COALESCE(failure_code, '')::text AS failure_code, COALESCE(corpus_id::text, '')::text AS corpus_id, attempt_count
FROM analysis_runs
WHERE owner_id = sqlc.arg(owner_id)::uuid AND id = sqlc.arg(run_id)::uuid;

-- name: LatestAnalysisRunAttempt :one
-- The newest attempt of a run, which status resolves against the live River
-- job.
SELECT attempt_number, river_job_id, state, COALESCE(failure_code, '')::text AS failure_code
FROM analysis_run_attempts
WHERE run_id = sqlc.arg(run_id)::uuid
ORDER BY attempt_number DESC
LIMIT 1;

-- name: AnalysisRunAttemptFinalizedAt :one
-- When a settled run's reported attempt finalized.
SELECT finalized_at
FROM analysis_run_attempts
WHERE run_id = sqlc.arg(run_id)::uuid AND attempt_number = sqlc.arg(attempt_number)::int;

-- name: CreateAnalysisRun :one
-- Creates the immutable run for a submission's snapshot identity with its first
-- attempt already counted.
INSERT INTO analysis_runs(owner_id, source_material_id, content_revision_id, snapshot_id,
                          analyzer_name, analyzer_version, config_identity, state, attempt_count)
VALUES (sqlc.arg(owner_id)::uuid, sqlc.arg(source_material_id)::uuid, sqlc.arg(content_revision_id)::uuid,
        sqlc.arg(snapshot_id)::uuid, sqlc.arg(analyzer_name)::text, sqlc.arg(analyzer_version)::text,
        sqlc.arg(config_identity)::text, 'queued', 1)
RETURNING id::text AS run_id;

-- name: CreateAnalysisJob :one
-- Records the River job as the owner's next display handle for the run.
INSERT INTO analysis_jobs(river_job_id, owner_id, source_material_id, content_hash, analysis_run_id, display_number)
VALUES (sqlc.arg(river_job_id)::bigint, sqlc.arg(owner_id)::uuid, sqlc.arg(source_material_id)::uuid,
        sqlc.arg(content_hash)::text, sqlc.arg(analysis_run_id)::uuid,
        (SELECT COALESCE(MAX(display_number), 0) + 1 FROM analysis_jobs WHERE owner_id = sqlc.arg(owner_id)::uuid))
RETURNING display_number;

-- name: IncrementAnalysisRunAttempt :one
-- Starts a fresh attempt for a queued run, returning the new attempt number.
UPDATE analysis_runs
SET attempt_count = attempt_count + 1, updated_at = now()
WHERE id = sqlc.arg(run_id)::uuid
RETURNING attempt_count;

-- name: InsertAnalysisRunAttempt :exec
-- Records one queued attempt tied to the River job that will run it.
INSERT INTO analysis_run_attempts(run_id, owner_id, source_material_id, attempt_number, river_job_id, state)
VALUES (sqlc.arg(run_id)::uuid, sqlc.arg(owner_id)::uuid, sqlc.arg(source_material_id)::uuid,
        sqlc.arg(attempt_number)::int, sqlc.arg(river_job_id)::bigint, 'queued');

-- name: FailAnalysisRun :exec
-- Marks a run failed with the stable Book preparation code.
UPDATE analysis_runs
SET state = 'failed', failure_code = sqlc.arg(failure_code)::text, updated_at = now(), completed_at = now()
WHERE owner_id = sqlc.arg(owner_id)::uuid AND id = sqlc.arg(run_id)::uuid;

-- name: FailOpenAnalysisAttempts :exec
-- Fails every attempt still open for a failed run.
UPDATE analysis_run_attempts
SET state = 'failed', failure_code = sqlc.arg(failure_code)::text, finalized_at = now()
WHERE run_id = sqlc.arg(run_id)::uuid AND state IN ('queued', 'running');

-- name: ResetAnalysisRunQueued :exec
-- Resets a failed or cancelled run so a fresh attempt can run.
UPDATE analysis_runs
SET state = 'queued', failure_code = NULL, started_at = NULL, completed_at = NULL, updated_at = now()
WHERE owner_id = sqlc.arg(owner_id)::uuid AND id = sqlc.arg(run_id)::uuid;

-- name: RecordAnalysisRequeuedHistory :exec
-- Records a retry in operational history.
INSERT INTO processing_history(owner_id, operation, status, details)
VALUES (sqlc.arg(owner_id)::uuid, 'analysis', 'queued', sqlc.arg(details)::jsonb);

-- name: AnalysisJobStatusRow :one
-- One analysis handle as status reads it inside its snapshot.
SELECT river_job_id, display_number, source_material_id::text AS source_material_id, progress,
       COALESCE(corpus_id::text, '')::text AS corpus_id, created_at,
       COALESCE(analysis_run_id::text, '')::text AS analysis_run_id
FROM analysis_jobs
WHERE owner_id = sqlc.arg(owner_id)::uuid AND river_job_id = sqlc.arg(river_job_id)::bigint;

-- name: LiveFinalizationAttempt :one
-- The live finalization attempt of a completed run, locked for cancellation.
SELECT river_job_id
FROM analysis_run_attempts
WHERE run_id = sqlc.arg(run_id)::uuid AND state IN ('queued', 'running')
ORDER BY attempt_number DESC
LIMIT 1
FOR UPDATE;

-- name: CancelAnalysisRunAttempt :exec
-- Cancels one live attempt of a completed run.
UPDATE analysis_run_attempts
SET state = 'cancelled', failure_code = NULL, finalized_at = now()
WHERE run_id = sqlc.arg(run_id)::uuid AND river_job_id = sqlc.arg(river_job_id)::bigint
  AND state IN ('queued', 'running');

-- name: CancelAnalysisRun :execrows
-- Cancels a queued or running run; no row means it already settled.
UPDATE analysis_runs
SET state = 'cancelled', failure_code = NULL, updated_at = now(), completed_at = now()
WHERE owner_id = sqlc.arg(owner_id)::uuid AND id = sqlc.arg(run_id)::uuid AND state IN ('queued', 'running');

-- name: CancelOpenAnalysisAttempts :exec
-- Cancels every attempt still open for a cancelled run.
UPDATE analysis_run_attempts
SET state = 'cancelled', failure_code = NULL, finalized_at = now()
WHERE run_id = sqlc.arg(run_id)::uuid AND state IN ('queued', 'running');

-- name: AnalysisRunArguments :one
-- The immutable identity and source fields a fresh attempt's River job needs.
SELECT r.id::text AS run_id, r.attempt_count, r.owner_id::text AS owner_id,
       r.source_material_id::text AS source_material_id,
       s.language, s.source_identifier, s.title,
       rev.content_digest, rev.revision_id::text AS content_revision_id,
       r.snapshot_id::text AS snapshot_id, r.config_identity
FROM analysis_runs r
JOIN source_materials s ON s.owner_id = r.owner_id AND s.id = r.source_material_id
JOIN source_content_revisions rev ON rev.owner_id = r.owner_id AND rev.source_material_id = r.source_material_id
  AND rev.revision_id = r.content_revision_id
WHERE r.owner_id = sqlc.arg(owner_id)::uuid AND r.id = sqlc.arg(run_id)::uuid;

-- name: GetCompletedAnalysis :one
-- The completed, book-bound analysis only while every identity in the source,
-- scope, run, corpus, artifact and job chain agrees.
SELECT r.id::text AS run_id, r.owner_id::text AS run_owner_id, r.source_material_id::text AS run_source_material_id,
       r.snapshot_id::text AS snapshot_id,
       r.analyzer_name AS run_analyzer_name, r.analyzer_version AS run_analyzer_version, r.config_identity,
       r.completed_at,
       j.river_job_id, j.display_number,
       s.language AS source_language, s.source_identifier, s.title AS source_title, s.media_type,
       rev.content_digest AS source_content_digest, rev.revision_id::text AS source_revision_id,
       rev.digest_version AS source_digest_version, s.created_at AS source_created_at,
       c.id::text AS corpus_id, c.artifact_hash, c.status AS corpus_status,
       c.analyzable_token_count, c.distinct_lemma_count, c.sentence_count, c.normalized_token_count,
       c.empty_sentence_count, c.median_sentence_token_count, c.p90_sentence_token_count, c.long_sentence_count,
       c.created_at AS corpus_created_at,
       a.language AS artifact_language, a.schema_version AS artifact_schema_version,
       a.normalization_profile, a.normalization_version,
       a.analyzer_name AS artifact_analyzer_name, a.analyzer_version AS artifact_analyzer_version,
       a.created_at AS artifact_created_at
FROM analysis_runs r
JOIN analysis_jobs j ON j.owner_id = r.owner_id AND j.analysis_run_id = r.id AND j.source_material_id = r.source_material_id
JOIN source_materials s ON s.owner_id = r.owner_id AND s.id = r.source_material_id
JOIN source_content_revisions rev ON rev.owner_id = r.owner_id AND rev.source_material_id = r.source_material_id
  AND rev.revision_id = r.content_revision_id
JOIN corpora c ON c.owner_id = r.owner_id AND c.id = r.corpus_id AND c.source_material_id = r.source_material_id
  AND c.analysis_run_id = r.id AND c.status = 'complete'
JOIN normalized_corpus_artifacts a ON a.content_hash = c.artifact_hash
WHERE r.owner_id = sqlc.arg(owner_id)::uuid
  AND r.source_material_id = sqlc.arg(source_material_id)::uuid
  AND r.id = sqlc.arg(run_id)::uuid
  AND r.state = 'completed';

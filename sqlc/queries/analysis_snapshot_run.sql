-- The snapshot analysis run lifecycle: beginning a run, recording its failure,
-- completing it, and reading the snapshot units the analyzer runs on. The
-- worker writes these through persistence; River enqueueing stays in analysis
-- on the same transaction.

-- name: MarkAnalysisRunRunning :exec
UPDATE analysis_runs
SET state='running', started_at=COALESCE(started_at, now()), updated_at=now()
WHERE owner_id=sqlc.arg(owner_id)::uuid AND id=sqlc.arg(run_id)::uuid AND state='queued';

-- name: MarkAnalysisRunAttemptRunning :exec
UPDATE analysis_run_attempts
SET state='running', started_at=COALESCE(started_at, now())
WHERE run_id=sqlc.arg(run_id)::uuid AND river_job_id=sqlc.arg(river_job_id)::bigint AND state='queued';

-- name: GetAnalysisRunState :one
SELECT state
FROM analysis_runs
WHERE owner_id=sqlc.arg(owner_id)::uuid AND id=sqlc.arg(run_id)::uuid;

-- name: RecordAnalysisAttemptFailure :exec
-- A cancelled attempt keeps its state and failure code; every other open or
-- just-completed attempt fails with the work's code.
UPDATE analysis_run_attempts
SET state=CASE WHEN state='cancelled' THEN state ELSE 'failed' END,
    failure_code=CASE WHEN state='cancelled' THEN failure_code ELSE sqlc.arg(failure_code)::text END,
    finalized_at=now()
WHERE run_id=sqlc.arg(run_id)::uuid AND river_job_id=sqlc.arg(river_job_id)::bigint
  AND state IN ('queued','running','completed');

-- name: InsertAnalysisFailureHistory :exec
INSERT INTO processing_history(owner_id, operation, status, details, completed_at)
VALUES(sqlc.arg(owner_id)::uuid, 'analysis', 'failed', sqlc.arg(details)::jsonb, now());

-- name: RecordAnalysisRunFailure :exec
-- A cancelled run keeps its state and failure code; every other queued or
-- running run fails with the work's code.
UPDATE analysis_runs
SET state=CASE WHEN state='cancelled' THEN state ELSE 'failed' END,
    failure_code=CASE WHEN state='cancelled' THEN failure_code ELSE sqlc.arg(failure_code)::text END,
    updated_at=now(),
    completed_at=CASE WHEN state='cancelled' THEN completed_at ELSE now() END
WHERE owner_id=sqlc.arg(owner_id)::uuid AND id=sqlc.arg(run_id)::uuid AND state IN ('queued','running');

-- name: AnalysisRunMatchesCurrentRevision :one
-- The analyzer may only run a run whose source still carries the exact
-- revision, snapshot and content digest the run was submitted for.
SELECT EXISTS(
  SELECT 1
  FROM analysis_runs r
  JOIN source_materials s ON s.owner_id=r.owner_id AND s.id=r.source_material_id
  JOIN source_content_revisions rev ON rev.owner_id=r.owner_id AND rev.source_material_id=r.source_material_id AND rev.revision_id=r.content_revision_id
  WHERE r.id=sqlc.arg(run_id)::uuid AND r.owner_id=sqlc.arg(owner_id)::uuid
    AND r.source_material_id=sqlc.arg(source_material_id)::uuid
    AND r.content_revision_id=sqlc.arg(content_revision_id)::uuid
    AND r.snapshot_id=sqlc.arg(snapshot_id)::uuid
    AND s.current_content_revision_id=r.content_revision_id AND s.current_snapshot_id=r.snapshot_id
    AND rev.content_digest=sqlc.arg(content_digest)::text
);

-- name: SetAnalysisJobProgress :exec
UPDATE analysis_jobs
SET progress=sqlc.arg(progress)::smallint, updated_at=now()
WHERE owner_id=sqlc.arg(owner_id)::uuid AND analysis_run_id=sqlc.arg(run_id)::uuid;

-- name: InsertAnalysisCompleteHistory :exec
INSERT INTO processing_history(owner_id, corpus_id, operation, status, details, completed_at)
VALUES(sqlc.arg(owner_id)::uuid, sqlc.arg(corpus_id)::uuid, 'analysis', 'complete', sqlc.arg(details)::jsonb, now());

-- name: CompleteAnalysisRun :exec
UPDATE analysis_runs
SET state='completed', corpus_id=sqlc.arg(corpus_id)::uuid, failure_code=NULL, updated_at=now(), completed_at=now(),
    native_tag_scheme=sqlc.narg(native_tag_scheme)::text, named_entity_labels=sqlc.arg(named_entity_labels)::text[]
WHERE owner_id=sqlc.arg(owner_id)::uuid AND id=sqlc.arg(run_id)::uuid AND state<>'cancelled';

-- name: CompleteAnalysisJob :exec
UPDATE analysis_jobs
SET corpus_id=sqlc.arg(corpus_id)::uuid, progress=100, updated_at=now()
WHERE owner_id=sqlc.arg(owner_id)::uuid AND analysis_run_id=sqlc.arg(run_id)::uuid;

-- name: ListSnapshotUnits :many
-- The units of the exact snapshot and content revision the analyzer runs on.
-- The snapshot join proves the pair is consistent; unit IDs may recur across
-- snapshots and revisions.
SELECT u.snapshot_id, u.unit_id, u.unit_order, u.manifest_id, u.title,
       u.source_href, u.resolved_href, u.text, u.start_offset, u.end_offset,
       u.landmark_types, u.convention_ancillary
FROM source_material_units u
JOIN source_material_unit_snapshots snap ON snap.owner_id=u.owner_id
 AND snap.source_material_id=u.source_material_id AND snap.snapshot_id=u.snapshot_id
 AND snap.content_revision_id=sqlc.arg(content_revision_id)::uuid
WHERE u.owner_id=sqlc.arg(owner_id)::uuid AND u.source_material_id=sqlc.arg(source_material_id)::uuid
  AND u.snapshot_id=sqlc.arg(snapshot_id)::uuid AND btrim(u.text)<>''
ORDER BY u.unit_order;

-- name: ListSnapshotUnitsWithoutText :many
-- The same units without their text: the selection rules only need text from a
-- snapshot that carries a Project Gutenberg header (ADR 0108).
SELECT u.snapshot_id, u.unit_id, u.unit_order, u.manifest_id, u.title,
       u.source_href, u.resolved_href, ''::text AS text, u.start_offset, u.end_offset,
       u.landmark_types, u.convention_ancillary
FROM source_material_units u
JOIN source_material_unit_snapshots snap ON snap.owner_id=u.owner_id
 AND snap.source_material_id=u.source_material_id AND snap.snapshot_id=u.snapshot_id
 AND snap.content_revision_id=sqlc.arg(content_revision_id)::uuid
WHERE u.owner_id=sqlc.arg(owner_id)::uuid AND u.source_material_id=sqlc.arg(source_material_id)::uuid
  AND u.snapshot_id=sqlc.arg(snapshot_id)::uuid AND btrim(u.text)<>''
ORDER BY u.unit_order;

-- name: SnapshotHasGutenbergHeader :one
-- Only a Project Gutenberg snapshot can recognise Distributor text (ADR 0108).
SELECT EXISTS(
  SELECT 1
  FROM source_material_units u
  JOIN source_material_unit_snapshots snap ON snap.owner_id=u.owner_id
   AND snap.source_material_id=u.source_material_id AND snap.snapshot_id=u.snapshot_id
   AND snap.content_revision_id=sqlc.arg(content_revision_id)::uuid
  WHERE u.owner_id=sqlc.arg(owner_id)::uuid AND u.source_material_id=sqlc.arg(source_material_id)::uuid
    AND u.snapshot_id=sqlc.arg(snapshot_id)::uuid AND btrim(u.text)<>''
    AND u.manifest_id='pg-header'
);

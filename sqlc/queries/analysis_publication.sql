-- Publishing a completed analysis run (ADR 0010). The statements analysis
-- runs while it holds its publication transaction: locking the run, its
-- attempt and the source Book, deciding whether and what to publish, and
-- recording the result.

-- name: AnalysisNeedsPublication :one
-- Whether a completed analysis is still the publication a retry must queue: its
-- source revision and snapshot are current, its corpus is complete, the Book
-- has no current analysis for it, and no newer run supersedes it.
SELECT EXISTS(
	SELECT 1 FROM source_materials s
	JOIN analysis_runs r ON r.owner_id=s.owner_id AND r.source_material_id=s.id
	JOIN corpora c ON c.owner_id=r.owner_id AND c.id=r.corpus_id AND c.analysis_run_id=r.id AND c.status='complete'
	JOIN books b ON b.owner_id=s.owner_id AND b.id=s.book_id
	LEFT JOIN current_analysis_identity current ON current.owner_id=b.owner_id AND current.book_id=b.id AND current.analysis_run_id=r.id
	WHERE r.owner_id=sqlc.arg(owner_id)::uuid AND r.id=sqlc.arg(run_id)::uuid
	  AND s.current_content_revision_id=r.content_revision_id AND s.current_snapshot_id=r.snapshot_id
	  AND current.analysis_run_id IS NULL
	  AND NOT EXISTS (
		SELECT 1 FROM analysis_runs newer
		LEFT JOIN analysis_jobs candidate_job ON candidate_job.owner_id=r.owner_id AND candidate_job.analysis_run_id=r.id
		LEFT JOIN analysis_jobs newer_job ON newer_job.owner_id=newer.owner_id AND newer_job.analysis_run_id=newer.id
		WHERE newer.owner_id=r.owner_id AND newer.source_material_id=r.source_material_id
		  AND newer.content_revision_id=r.content_revision_id AND newer.snapshot_id=r.snapshot_id
		  AND ((candidate_job.display_number IS NOT NULL AND newer_job.display_number > candidate_job.display_number)
		    OR (candidate_job.display_number IS NULL AND newer.created_at > r.created_at))
	  )
);

-- name: LockAnalysisRunForPublication :one
-- Publishes under the run's row lock, so the state it reports cannot change
-- before the publication commits.
SELECT state FROM analysis_runs WHERE owner_id=sqlc.arg(owner_id)::uuid AND id=sqlc.arg(run_id)::uuid FOR UPDATE;

-- name: LockAnalysisAttemptForPublication :one
-- Publishes under the attempt's row lock. A missing attempt leaves the caller
-- with no state to act on.
SELECT state FROM analysis_run_attempts WHERE run_id=sqlc.arg(run_id)::uuid AND river_job_id=sqlc.arg(river_job_id)::bigint FOR UPDATE;

-- name: LockBookForAnalysisPublication :one
-- Locks the Book that owns the publication's source, serializing replacement of
-- its current analysis. A source that is not linked to a Book returns no row.
SELECT b.id::text FROM books b
JOIN source_materials s ON s.owner_id=b.owner_id AND s.book_id=b.id AND s.owner_id=sqlc.arg(owner_id)::uuid AND s.id=sqlc.arg(source_material_id)::uuid
WHERE b.owner_id=sqlc.arg(owner_id)::uuid FOR UPDATE OF b;

-- name: AnalysisRunIsPublicationEligible :one
-- Whether the completed run may become the Book's current analysis: its source
-- revision and snapshot are current and no newer run superseded it.
SELECT EXISTS(
	SELECT 1
	FROM analysis_runs r
	JOIN source_materials s ON s.owner_id=r.owner_id AND s.id=r.source_material_id AND s.book_id=sqlc.arg(book_id)::uuid
	JOIN corpora c ON c.owner_id=r.owner_id AND c.id=r.corpus_id AND c.source_material_id=r.source_material_id AND c.analysis_run_id=r.id AND c.status='complete'
	WHERE r.owner_id=sqlc.arg(owner_id)::uuid AND r.id=sqlc.arg(run_id)::uuid AND r.state='completed'
	  AND s.current_content_revision_id=r.content_revision_id AND s.current_snapshot_id=r.snapshot_id
	  AND NOT EXISTS (
		SELECT 1 FROM analysis_runs newer
		LEFT JOIN analysis_jobs candidate_job ON candidate_job.owner_id=r.owner_id AND candidate_job.analysis_run_id=r.id
		LEFT JOIN analysis_jobs newer_job ON newer_job.owner_id=newer.owner_id AND newer_job.analysis_run_id=newer.id
		WHERE newer.owner_id=r.owner_id AND newer.source_material_id=r.source_material_id
		  AND newer.content_revision_id=r.content_revision_id AND newer.snapshot_id=r.snapshot_id
		  AND ((candidate_job.display_number IS NOT NULL AND newer_job.display_number > candidate_job.display_number)
		    OR (candidate_job.display_number IS NULL AND newer.created_at > r.created_at))
	  )
);

-- name: AnalysisPublicationCorpusID :one
-- The corpus a completed run publishes, for its Browse projection.
SELECT corpus_id::text FROM analysis_runs WHERE owner_id=sqlc.arg(owner_id)::uuid AND id=sqlc.arg(run_id)::uuid;

-- name: PromoteBookCurrentAnalysis :exec
-- Promotes the run to the Book's current analysis, changing nothing when it is
-- already current.
INSERT INTO book_current_analyses(owner_id,book_id,source_material_id,analysis_run_id,promoted_at)
VALUES(sqlc.arg(owner_id)::uuid,sqlc.arg(book_id)::uuid,sqlc.arg(source_material_id)::uuid,sqlc.arg(analysis_run_id)::uuid,now())
ON CONFLICT(owner_id,book_id) DO UPDATE SET source_material_id=excluded.source_material_id,analysis_run_id=excluded.analysis_run_id,promoted_at=excluded.promoted_at
WHERE book_current_analyses.analysis_run_id IS DISTINCT FROM excluded.analysis_run_id;

-- name: CompleteAnalysisPublicationAttempt :exec
-- Completes the attempt that published the run.
UPDATE analysis_run_attempts SET state='completed',failure_code=NULL,finalized_at=now()
WHERE run_id=sqlc.arg(run_id)::uuid AND river_job_id=sqlc.arg(river_job_id)::bigint AND state IN ('queued','running');

-- name: CompleteAnalysisPublicationProgress :exec
-- Reports the publication's completion on the analysis job.
UPDATE analysis_jobs SET progress=100,updated_at=now()
WHERE owner_id=sqlc.arg(owner_id)::uuid AND analysis_run_id=sqlc.arg(run_id)::uuid;

-- name: LockBookForAnalysisAdmission :one
-- Locks a Book an analysis submission or update names, so the check and job
-- insertion linearize with a concurrent current-reading transition.
SELECT id::text FROM books WHERE owner_id=sqlc.arg(owner_id)::uuid AND id=sqlc.arg(book_id)::uuid FOR UPDATE;

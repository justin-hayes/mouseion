-- Construction rebuild (ADR 0123): the run-locking read and the startup scan
-- that reconcile built occurrences with the shipped detector version.

-- name: ConstructionRebuildTarget :one
-- The run's stored marker version, read under a row lock so concurrent
-- rebuilds of one run serialize. Zero means the run has no marker yet; no row
-- means the run is gone, unfinished, or stores no AGDT syntax, so there is
-- nothing to rebuild. A marker version is always positive (CHECK).
SELECT COALESCE(m.detector_version, 0)
  FROM analysis_runs r
  LEFT JOIN construction_run_markers m ON m.analysis_run_id=r.id
 WHERE r.owner_id=sqlc.arg(owner_id)::uuid AND r.id=sqlc.arg(run_id)::uuid
   AND r.state='completed' AND r.syntax_state='native_agdt'
   FOR UPDATE OF r;

-- name: ListConstructionRebuildTargets :many
-- One target per completed native_agdt run, of any owner and whether current,
-- pinned or superseded, whose marker is missing or older than the shipped
-- detector version. Startup reconciliation queues one rebuild for each.
SELECT r.owner_id, r.id AS run_id
  FROM analysis_runs r
  LEFT JOIN construction_run_markers m ON m.analysis_run_id=r.id
 WHERE r.state='completed' AND r.syntax_state='native_agdt'
   AND (m.analysis_run_id IS NULL OR m.detector_version < sqlc.arg(detector_version)::int)
 ORDER BY r.owner_id, r.id;

-- Discard queued Catalog sync and Catalog entry cover River jobs (ADR 0147,
-- ADR 0038).
--
-- Data-only: no schema changes. The Catalog sync worker (`catalogue_sync`) and
-- the Catalog entry cover worker (`catalog_entry_cover`) are retired in the
-- same deploy, so a job still queued would fail as an unregistered kind until
-- River discarded it. Nothing enqueues either kind any more. A running job is
-- removed too: no worker for the kind remains after the deploy, so a rescued
-- running job would only be retried and fail.
--
-- Ownership: the release operator, through the normal migration Up. Only
-- non-final states are removed ("queued": available, pending, retryable,
-- scheduled; and running); completed, cancelled and discarded rows stay as
-- queue history. The to_regclass guard keeps a fresh install working, since
-- application migrations run before River's schema exists. The file runs in
-- one implicit transaction, takes row locks only, and matches only rows that
-- still need removing, so a rerun changes nothing and a retry after a failure
-- is safe. A final check raises, and so rolls the file back, if any live job
-- of either kind remains.
--
-- Failure detection and recovery: golang-migrate marks the version dirty when
-- the file fails (for example the final check raising because a job was
-- enqueued during the run) and refuses to start until it is cleared. The
-- operator reads the error in the server log, stops any process still
-- enqueuing either kind, forces the version back to the one before 000110
-- (the highest migration below it: 000109 once #3069 has shipped, so
-- migrate force 109; otherwise 000107, so migrate force 107), and restarts so
-- this migration runs again; the rerun is safe because it only matches rows
-- that still need removing.
--
-- Rollback: nothing is restored; the discarded jobs cannot run without their
-- workers. Periodic sync schedules were in-memory and are not persisted.
DO $$
DECLARE
    remaining bigint;
BEGIN
    IF to_regclass('public.river_job') IS NOT NULL THEN
        DELETE FROM public.river_job
        WHERE kind IN ('catalogue_sync', 'catalog_entry_cover')
          AND state IN ('available', 'pending', 'running', 'retryable', 'scheduled');

        SELECT count(*) INTO remaining
        FROM public.river_job
        WHERE kind IN ('catalogue_sync', 'catalog_entry_cover')
          AND state IN ('available', 'pending', 'running', 'retryable', 'scheduled');
        IF remaining <> 0 THEN
            RAISE EXCEPTION 'migration 110: % live catalog sync or entry cover jobs remain', remaining;
        END IF;
    END IF;
END
$$;

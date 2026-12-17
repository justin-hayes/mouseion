-- Discard queued Primer preparation River jobs (ADR 0196 §8, ADR 0038;
-- ticket #4150).
--
-- Data-only: no schema changes. The paired structural migration 000162 drops
-- the Primer tables. The Primer preparation lane and worker are retired
-- (#4146-#4151), so a leftover job of kind study_prepare_primer_material would
-- fail as an unregistered kind until River discarded it. Every row of that kind
-- is removed in every state (available, pending, running, retryable, scheduled,
-- completed, cancelled and discarded): no job of the retired kind is left,
-- unlike the live-only cleanups in 000067 and 000110. An unrelated kind's jobs,
-- live and final, are untouched, and no other table or row is changed.
--
-- Ownership: the release operator, through the normal migration Up. The
-- to_regclass guard keeps a fresh install working, since application migrations
-- run before River's schema exists. golang-migrate records the version, so the
-- migration runs once, as one transaction. The DELETE takes row locks only on
-- matching River rows and matches only the retired kind, so rerunning the file
-- after success changes nothing and a retry is safe.
--
-- Failure detection: a malformed statement makes the migration abort; after
-- success to_regclass('public.river_job') holds no row of kind
-- study_prepare_primer_material. golang-migrate marks the version dirty when
-- the file fails and refuses to start until it is cleared: read the error in
-- the server log, fix the reported cause, `migrate force 162` (the migration
-- before 163), and restart so 163 runs again.
--
-- Rollback and recovery: forward-only (ADR 0038, ADR 0070). Nothing is
-- restored: the discarded jobs cannot run without their worker. Recovery from a
-- production mistake restores the pre-migration database backup; the down
-- migration is a development no-op and never restores the deleted jobs.
DO $$
BEGIN
    IF to_regclass('public.river_job') IS NOT NULL THEN
        DELETE FROM public.river_job
        WHERE kind = 'study_prepare_primer_material';
    END IF;
END
$$;

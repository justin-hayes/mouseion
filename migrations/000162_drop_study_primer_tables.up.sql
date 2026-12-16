-- Drop the Primer storage and delete leftover Primer preparation jobs (ADR 0196
-- §8; ticket #4150). The Primer lane, Primer cards and pre-screens are retired:
-- #4146-#4149 removed every reader and writer, and the no-op worker for the
-- retired job kind is removed in the same deploy. This migration removes the
-- stored structure and the leftover queue rows.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Compatibility boundary: an application version from before #4150 still reads
-- and writes study_primer_batch and study_primer_card and enqueues
-- study_prepare_primer_material, so stop it before this migration runs; no old
-- and new application versions may run against the schema at the same time.
-- Impact: drops public.study_primer_card then public.study_primer_batch and
-- their indexes and constraints (the card's foreign key to study_material is
-- dropped with the child, not from study_material). Their stored rows are
-- discarded with the tables. The same file deletes, as data-only cleanup, every
-- public.river_job row of kind 'study_prepare_primer_material' in every state
-- (available, pending, running, retryable, scheduled, completed, cancelled and
-- discarded): the ticket requires no job of the retired kind left, unlike the
-- live-only cleanup in 000067/000110. An unrelated kind's jobs, live and final,
-- are untouched. public.study_screening_not_yet, public.study_already_known_event
-- (including source='priming' rows and the source check constraint from 000153)
-- and every other Study and Reading table and row are untouched.
--
-- Locking: the drop takes ACCESS EXCLUSIVE locks on each dropped table and
-- brief locks on the referenced study_material and users tables; it is a short
-- catalog operation. The job cleanup takes row locks on the matching River rows
-- only.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. To tell an unapplied 161 from a
-- failed 162, read schema_migrations: version 161 with dirty = false means 162
-- never ran, so restart; version 162 with dirty = true means the failed run
-- applied nothing, so fix the reported cause, `migrate force 161` (the
-- migration before 162), and restart so the migration runs 162 again. See
-- doc/operations.md ("Start the rest of the stack"). The DELETE matches only
-- rows of the retired kind, so repeating it changes nothing; the DROP TABLE
-- statements are plain, not IF EXISTS (like 000122), relying on golang-migrate
-- applying the version once, and a manual rerun of the file after success fails
-- on the missing tables.
--
-- Failure detection: a malformed statement makes the migration abort; a
-- wrong-but-valid shape would surface as a startup query naming a dropped
-- table, and after the migration to_regclass('public.study_primer_card') and
-- to_regclass('public.study_primer_batch') are NULL with no river_job row of
-- kind 'study_prepare_primer_material'. The to_regclass guard keeps a fresh
-- install working, since application migrations run before River's schema
-- exists.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070).
-- Restore the pre-migration database backup; the down migration recreates both
-- tables empty in their final 000161 shape as a development convenience, never
-- restores their rows, and does not restore the deleted jobs. A production
-- rollback never relies on the down migration.
--
-- Destructive structural DDL and data-only job discard.

-- Drop the child card table before its batch parent.
DROP TABLE public.study_primer_card;
DROP TABLE public.study_primer_batch;

DO $$
BEGIN
    IF to_regclass('public.river_job') IS NOT NULL THEN
        DELETE FROM public.river_job
        WHERE kind = 'study_prepare_primer_material';
    END IF;
END
$$;

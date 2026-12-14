-- A Pre-screened word met in Read text enters study as Already known (ADR 0190
-- §5, §10; spec #4025, ticket #4033). The word's Already-known event gains the
-- source 'priming', so an entry from a pre-screen can be told apart from an
-- introduction, the ADR 0136 backfill or a Screening page. The word enters as
-- Screening's write path enters one, and shares Screening's first-review spread.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one check constraint is replaced on study_already_known_event; no
-- column, index or row changes.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs in one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. To tell an unapplied 152 from a
-- failed 153, read schema_migrations: version 152 with dirty = false means 153
-- never ran, so restart; version 153 with dirty = true means the failed run
-- applied nothing, so fix the reported cause, `migrate force 152` (the
-- migration before 153), and restart so the migration runs 153 again. See
-- doc/operations.md ("Start the rest of the stack").
--
-- Failure detection: a malformed statement leaves the old constraint in place
-- and the migration aborts; a wrong-but-valid shape surfaces as a Pre-screened
-- entry failing the source check.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration restores the three older sources; it fails while any priming
-- event exists, so those rows must be deleted by hand first if their history
-- may be lost.
ALTER TABLE public.study_already_known_event
    DROP CONSTRAINT study_already_known_event_source_check,
    ADD CONSTRAINT study_already_known_event_source_check
        CHECK (source IN ('introduction', 'backfill', 'screening', 'priming'));

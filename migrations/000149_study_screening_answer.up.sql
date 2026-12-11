-- Screening answers Already known many words at a time (ADR 0179 §6, §11; spec
-- #3682, ticket #3684). A confirmed Screening page records each word as an
-- Already-known event with the new source 'screening', so a screened claim can
-- be told apart from an introduction or the ADR 0136 backfill.
--
-- The placeholder Study material needs no change: 000068's
-- study_material_omission_check only requires a non-blank reason on an
-- unpreparable record, so the new reason 'screening' is already allowed. This
-- migration deliberately adds no enumeration constraint for it; the reasons
-- stay Go constants (domain.StudyOmission*).
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one check constraint is replaced on study_already_known_event; no
-- column, index or row changes.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs in one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. To tell an unapplied 148 from a
-- failed 149, read schema_migrations: version 148 with dirty = false means 149
-- never ran, so restart; version 149 with dirty = true means the failed run
-- applied nothing, so fix the reported cause, `migrate force 148` (the
-- migration before 149), and restart so the migration runs 149 again. See
-- doc/operations.md ("Start the rest of the stack").
--
-- Failure detection: a malformed statement leaves the event constraint absent
-- and the migration aborts; a wrong-but-valid shape surfaces as a Screening
-- confirmation failing the source check.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration restores the two older sources; it fails while any screening
-- event exists, so those rows must be deleted by hand first if the history may
-- be lost.
ALTER TABLE public.study_already_known_event
    DROP CONSTRAINT study_already_known_event_source_check,
    ADD CONSTRAINT study_already_known_event_source_check
        CHECK (source IN ('introduction', 'backfill', 'screening'));

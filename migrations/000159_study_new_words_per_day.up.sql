-- A learner's daily new-word intake per study language (ADR 0193 §3, §9, §11;
-- spec #4093, ticket #4105). study_language_setting gains a nullable
-- new_words_per_day checked to 0, 5, 10, 20 or 30; a NULL value reads as the
-- default 10 and no row at all reads as 10 too, so no existing row is
-- backfilled. The setting changes only the next plan made, never an existing
-- one.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one nullable column with its check constraint on an existing table;
-- no existing column or row changes, and no backfill. A NULL value is the
-- default 10.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. To tell an unapplied 159 from a
-- failed 159, read schema_migrations: version 158 with dirty = false means 159
-- never ran, so restart; version 159 with dirty = true means the failed run
-- applied nothing, so fix the reported cause, `migrate force 158` (the
-- migration before 159), and restart so the migration runs 159 again. See
-- doc/operations.md ("Start the rest of the stack").
--
-- Failure detection: a malformed statement makes the migration abort; a
-- wrong-but-valid shape surfaces when Study reads or writes the setting as a
-- query error, and the check constraint rejects a value outside the allowed
-- options.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration drops the column and its constraint; it is a development
-- convenience, not a supported production rollback, and loses every learner's
-- chosen New words a day.
ALTER TABLE public.study_language_setting
    ADD COLUMN new_words_per_day integer NULL,
    ADD CONSTRAINT study_language_setting_new_words_per_day_check
        CHECK (new_words_per_day IN (0, 5, 10, 20, 30));

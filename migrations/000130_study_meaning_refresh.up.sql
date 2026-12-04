-- Meaning-refresh note (ADR 0154 §5, spec #3218, ticket #3221). A Study
-- material refresh keeps the word's Study progress but replaces its Learned
-- meaning with the new Gloss. meaning_refreshed_at records when a refresh
-- changed that meaning, so the word's next card can say so until the learner
-- answers; it is null for a word whose refreshes kept the same meaning and for
-- a word that was never refreshed. It is derived against the last review the
-- way the Corrected mark is, and it is never the Corrected mark: a refresh is
-- not a correction.
--
-- study_report.previous_meaning_refreshed_at is the same instant when an
-- Unsuitable-context report was made, so Undo restores it with the report's
-- other saved progress fields.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: two nullable columns with no default and no backfill; no existing
-- row is rewritten.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. Fix the reported cause and
-- `migrate force 129` (the migration before 130), then migrate up again.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration is a development convenience, not a supported production
-- rollback; it drops both columns.
ALTER TABLE public.study_progress ADD COLUMN meaning_refreshed_at timestamptz;

ALTER TABLE public.study_report ADD COLUMN previous_meaning_refreshed_at timestamptz;

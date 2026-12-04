-- Review-context scans that found a word's Corpus exhausted (ADR 0157 §9,
-- spec #3281, ticket #3289). Preparation records a row when a completed scan
-- found no unassessed candidate, so opening Today does not queue the word
-- again. exhausted_at is when that scan began. A row is never cleared: it stops
-- applying once the language's Corpus changes or the word lapses after it,
-- which EnqueueReviewContextPreparation reads from My Books, completed analysis
-- runs, confirmed Lemma corrections and Occurrence exclusions, Idiom count
-- rebuilds and the review log. The Study scheduler does not touch it.
--
-- The shape is Fluency's scan table: one row per exhausted word, keyed
-- (owner_id, progress_id), with both foreign keys cascading on delete.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one new table; no existing row is rewritten and there is no backfill.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. Fix the reported cause and
-- `migrate force 131` (the migration before 132), then migrate up again.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration is a development convenience, not a supported production
-- rollback: it discards every recorded Review-context scan, so exhausted words
-- are scanned again.
CREATE TABLE public.study_review_context_scan (
    owner_id uuid NOT NULL,
    progress_id uuid NOT NULL,
    exhausted_at timestamptz NOT NULL,
    CONSTRAINT study_review_context_scan_pkey PRIMARY KEY (owner_id, progress_id),
    CONSTRAINT study_review_context_scan_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_review_context_scan_progress_fkey FOREIGN KEY (owner_id, progress_id) REFERENCES public.study_progress(owner_id, id) ON DELETE CASCADE
);

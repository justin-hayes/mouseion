-- Fluency is retired (ADR 0157, spec #3295): its contexts, responses and scans
-- are dropped with no archive, and nothing replaces them. Study progress,
-- Study material, Learned meanings, Review contexts, reports, discards and the
-- review log are untouched.
--
-- Precondition: #3438 has deployed and its seed pass has run, so every agreeing
-- Fluency context a Mature review could still use has already been copied into
-- a Review context (ADR 0157 §8, spec #3295's release check). Verify that on
-- the database being migrated, before this migration starts. The pass is the
-- River job kind `study_seed_review_contexts` on the `study` queue; the
-- every-learner pass, queued at server start, carries no owner:
--
--   SELECT state, count(*), max(finalized_at)
--     FROM river_job
--    WHERE kind = 'study_seed_review_contexts'
--      AND coalesce(args->>'owner_id', '') = ''
--    GROUP BY state;
--
-- It has completed when that query returns a `completed` row and none in
-- `available`, `running`, `scheduled` or `retryable`, and no `discarded` row
-- for its latest run (compare `finalized_at`, so an earlier failed pass does
-- not hide the one that succeeded). A `discarded` or `retryable` pass has not
-- completed: leave #3438 deployed so a later server start queues another pass,
-- and repeat the query. Do not migrate until it completes.
-- Compatibility boundary: the previous application version still reads and
-- writes these tables, so stop it before this migration runs; no old and new
-- application versions may run against the schema at the same time.
--
-- The seed reference on study_review_context is dropped with the tables it
-- points at: its column, index and foreign key go with this migration. Rows
-- the #3438 seed pass copied still name the Fluency context they came from;
-- dropping the column discards that link but keeps the Review context. The
-- down script does not restore the column.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: drops three tables, one function and one trigger, and removes one
-- nullable column and its index from study_review_context. The rows are the
-- retired Fluency data, which is discarded; locks are ACCESS EXCLUSIVE on the
-- dropped tables and on study_review_context for the short DDL.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. Fix the reported cause and
-- `migrate force 138`, then migrate up again.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration recreates the three empty tables, their constraints, indexes,
-- trigger and function only; Fluency rows and the dropped seed column are not
-- restored. A production rollback restores the pre-migration backup instead.
--
-- Structural DDL only.
ALTER TABLE public.study_review_context
    DROP CONSTRAINT study_review_context_seed_fkey;

DROP INDEX public.study_review_context_seed_idx;

ALTER TABLE public.study_review_context
    DROP COLUMN seeded_from_fluency_context_id;

DROP TABLE public.study_fluency_response;

DROP TABLE public.study_fluency_scan;

DROP TABLE public.study_fluency_context;

DROP FUNCTION public.study_fluency_response_append_only();

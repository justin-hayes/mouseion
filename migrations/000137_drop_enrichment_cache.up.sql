-- Drop the retired external enrichment cache (issue #3339). #3235 removed the
-- cache-backed Enrich pipeline, and the server had already built its only
-- enrichment.Service with a nil cache, so no production code read or wrote
-- this table. It also held the sense_selection and fallback_gloss columns from
-- ADR 0069's retired index-based sense selection.
--
-- Precondition: confirmed nothing else depends on the table. No foreign key,
-- view or function references enrichment_cache; its only trigger is
-- enrichment_cache_immutable, which calls reject_enrichment_cache_mutation().
-- No code outside gen/sqlc mentions it, and the schema-only integration tests
-- are removed in the same change.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: drops one table and one function; the table's trigger goes with it.
-- The rows are disposable cache entries that were never read, so the drop loses
-- no learner data. ACCESS EXCLUSIVE locks the dropped table briefly.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. Fix the reported cause and
-- `migrate force 136`, then migrate up again.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration recreates the empty table shape, trigger and function only;
-- the cache rows are not restored. A production rollback restores the
-- pre-migration backup instead.
--
-- Structural DDL only.
DROP TRIGGER enrichment_cache_immutable ON public.enrichment_cache;

DROP TABLE public.enrichment_cache;

DROP FUNCTION public.reject_enrichment_cache_mutation();

-- Drop the never-written corpus_tokens.named_entity column (ADR 0148
-- decision 2). No production code has ever written or read it; named entities
-- live in corpus_named_entities (migration 000114) instead.
--
-- The guard enforces the pre-drop check inside the migration itself: it refuses
-- to drop the column while any row holds a value, so a database that somehow
-- wrote it is not silently discarded. It scans the table once.
--
-- Recovery when the guard blocks the upgrade (ADR 0038): no production code
-- ever wrote this column, so a blocked upgrade means a hand-written or
-- pre-release database holds evidence the drop would lose. Stop the upgrade
-- before any other migration runs, take a backup that includes corpus_tokens
-- (pg_dump of the database or of that table), and inspect the rows:
--
--   SELECT owner_id, analysis_run_id, corpus_id, sentence_ordinal,
--          token_ordinal, named_entity
--     FROM public.corpus_tokens
--    WHERE named_entity IS NOT NULL;
--
-- Copy any values worth keeping into a separate table or file, then either
-- clear the column (UPDATE ... SET named_entity = NULL) or drop it by hand and
-- re-run the migration. The backup is the rollback: the down migration
-- restores only an empty column, never the discarded values.
--
-- Structural DDL only, with no backfill. Forward-only in production (ADR 0038,
-- ADR 0070).
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM public.corpus_tokens WHERE named_entity IS NOT NULL) THEN
        RAISE EXCEPTION 'corpus_tokens.named_entity has data; refusing to drop it';
    END IF;
END $$;

ALTER TABLE public.corpus_tokens
    DROP COLUMN named_entity;

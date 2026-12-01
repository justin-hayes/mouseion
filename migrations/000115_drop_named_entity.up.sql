-- Drop the never-written corpus_tokens.named_entity column (ADR 0148
-- decision 2). No production code has ever written or read it; named entities
-- live in corpus_named_entities (migration 000114) instead.
--
-- The guard enforces the pre-drop check inside the migration itself: it refuses
-- to drop the column while any row holds a value, so a database that somehow
-- wrote it is not silently discarded. It scans the table once.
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

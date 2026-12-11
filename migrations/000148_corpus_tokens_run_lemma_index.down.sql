-- The development convenience rollback of 000148 (ADR 0038, ADR 0070). It
-- drops the index; production rollback is forward-only.
DROP INDEX IF EXISTS public.corpus_tokens_run_lemma_idx;

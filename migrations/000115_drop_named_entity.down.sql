-- Development convenience only (ADR 0038, ADR 0070). The restored column is
-- nullable and empty: the values it held before the drop are not recovered.
ALTER TABLE public.corpus_tokens
    ADD COLUMN named_entity text;

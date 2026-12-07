-- Forward-only in production (ADR 0038, ADR 0070). Dropping the index loses no
-- data; the Encounter, Read text and Study material position reads stay correct
-- without it, only slow.
DROP INDEX IF EXISTS public.corpus_sentences_unit_offset_idx;

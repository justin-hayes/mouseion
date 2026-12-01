-- A Multiword token is a written token the analyzer expanded into several
-- words (German zum = zu + dem, Italian dirglielo = dir + glie + lo). The words
-- are ordinary corpus_tokens rows; this table keeps the written form they came
-- from so that views can show it once, with its words beneath. A Multiword
-- token is not a vocabulary occurrence, so it never appears in corpus_tokens.
--
-- first_word_ordinal and last_word_ordinal are inclusive token_ordinal values of
-- the same sentence. Words keep the token's span (start_offset, end_offset here
-- is that same span).
--
-- Structural DDL only, with no backfill: existing runs keep their rows
-- unchanged and get no Multiword tokens until they are analysed again
-- (Analysis update, ADR 0107). Forward-only in production (ADR 0038, ADR 0070).
CREATE TABLE public.corpus_multiword_tokens (
    owner_id uuid NOT NULL,
    analysis_run_id uuid NOT NULL,
    corpus_id uuid NOT NULL,
    sentence_ordinal bigint NOT NULL,
    first_word_ordinal bigint NOT NULL,
    last_word_ordinal bigint NOT NULL,
    written_form text NOT NULL,
    start_offset bigint NOT NULL,
    end_offset bigint NOT NULL,
    CONSTRAINT corpus_multiword_tokens_pkey PRIMARY KEY (analysis_run_id, sentence_ordinal, first_word_ordinal),
    CONSTRAINT corpus_multiword_tokens_written_form_check CHECK (written_form <> ''),
    CONSTRAINT corpus_multiword_tokens_first_word_check CHECK (first_word_ordinal >= 0),
    CONSTRAINT corpus_multiword_tokens_range_check CHECK (last_word_ordinal >= first_word_ordinal),
    CONSTRAINT corpus_multiword_tokens_offset_check CHECK (start_offset >= 0 AND end_offset >= start_offset),
    -- Owner-scoped and cascading exactly like corpus_tokens.
    CONSTRAINT corpus_multiword_tokens_sentence_fkey
        FOREIGN KEY (owner_id, corpus_id, analysis_run_id, sentence_ordinal)
        REFERENCES public.corpus_sentences(owner_id, corpus_id, analysis_run_id, sentence_ordinal) ON DELETE CASCADE
);

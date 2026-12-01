-- Named entities: a typed span of words the analyzer recognized as a name
-- (ADR 0148). German, Italian and French runs carry them; Modern Greek and
-- imported analyses have none and keep the PROPN exclusion.
--
-- first_word_ordinal and last_word_ordinal are inclusive token_ordinal values
-- of the same sentence. The words are ordinary corpus_tokens rows; an entity
-- is not a vocabulary occurrence. type is the mapped type, one of person,
-- place, organisation or other; the model's own labels are not stored per
-- span.
--
-- Structural DDL only, with no backfill: existing runs keep their rows
-- unchanged and get no entities until they are analysed again (Analysis
-- update, ADR 0107). Forward-only in production (ADR 0038, ADR 0070).
CREATE TABLE public.corpus_named_entities (
    owner_id uuid NOT NULL,
    analysis_run_id uuid NOT NULL,
    corpus_id uuid NOT NULL,
    sentence_ordinal bigint NOT NULL,
    first_word_ordinal bigint NOT NULL,
    last_word_ordinal bigint NOT NULL,
    type text NOT NULL,
    CONSTRAINT corpus_named_entities_pkey PRIMARY KEY (analysis_run_id, sentence_ordinal, first_word_ordinal),
    CONSTRAINT corpus_named_entities_type_check CHECK (type IN ('person', 'place', 'organisation', 'other')),
    CONSTRAINT corpus_named_entities_first_word_check CHECK (first_word_ordinal >= 0),
    CONSTRAINT corpus_named_entities_range_check CHECK (last_word_ordinal >= first_word_ordinal),
    -- Owner-scoped and cascading exactly like corpus_tokens.
    CONSTRAINT corpus_named_entities_sentence_fkey
        FOREIGN KEY (owner_id, corpus_id, analysis_run_id, sentence_ordinal)
        REFERENCES public.corpus_sentences(owner_id, corpus_id, analysis_run_id, sentence_ordinal) ON DELETE CASCADE
);

-- Review contexts (ADR 0157 §13, spec #3281, ticket #3284). A Review context is
-- another sentence in which a Mature word has its Learned meaning, so a review
-- proves recognition of the word rather than of its one introducing sentence.
-- It is owned by the learner and belongs to the word's Study progress. Contexts
-- are words only (no item_kind): preparation never selects an Idiom, and the
-- progress foreign key ties the row to the word.
--
-- The source occurrence (Book, analysis run, corpus, sentence and token) is
-- plain data, not a foreign key: a replaced analysis must not delete a sentence
-- the learner has been shown. The assessment columns mirror a Fluency context:
-- agreement is the provider's answer to whether the occurrence uses the learned
-- meaning, reason is why (only same-meaning agrees), and a disagreeing context
-- is kept with its reason, Gloss and translation as evidence of the word's other
-- uses; it is never shown. An agreeing row always carries a Gloss and
-- translation. The form columns record the form the context was chosen for and
-- ranking_step the step that chose it (ADR 0157 §4). A seeded context names the
-- agreeing Fluency context it was copied from (ADR 0157 §8), at most once.
--
-- "Used" is not a column: a context is used exactly when a review-log row
-- references it, which keeps the append-only log the record of what the learner
-- saw. There is no backfill; reviews logged before D1 keep NULL context columns.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one new table and two nullable columns on study_review_log; no
-- existing row is rewritten.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. Fix the reported cause and
-- `migrate force 131` (the migration before 132), then migrate up again.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration is a development convenience, not a supported production
-- rollback; it drops both columns and the table.
CREATE TABLE public.study_review_context (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    progress_id uuid NOT NULL,
    agreement text NOT NULL,
    reason text NOT NULL,
    book_id uuid NOT NULL,
    analysis_run_id uuid NOT NULL,
    corpus_id uuid NOT NULL,
    sentence_ordinal bigint NOT NULL,
    token_ordinal bigint NOT NULL,
    sentence text NOT NULL,
    target_word text NOT NULL,
    gloss text DEFAULT ''::text NOT NULL,
    sentence_translation text DEFAULT ''::text NOT NULL,
    sentence_translation_targets jsonb DEFAULT '[]'::jsonb NOT NULL,
    cited_sense_ids text[] DEFAULT '{}'::text[] NOT NULL,
    cited_entry_ids text[] DEFAULT '{}'::text[] NOT NULL,
    dictionary_pin text DEFAULT ''::text NOT NULL,
    form_surface text DEFAULT ''::text NOT NULL,
    form_features text DEFAULT ''::text NOT NULL,
    form_split boolean DEFAULT false NOT NULL,
    ranking_step smallint NOT NULL,
    seeded_from_fluency_context_id uuid,
    created_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT study_review_context_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_review_context_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_review_context_progress_fkey FOREIGN KEY (owner_id, progress_id) REFERENCES public.study_progress(owner_id, id),
    CONSTRAINT study_review_context_seed_fkey FOREIGN KEY (owner_id, seeded_from_fluency_context_id) REFERENCES public.study_fluency_context(owner_id, id),
    CONSTRAINT study_review_context_agreement_check CHECK ((agreement = ANY (ARRAY['agrees'::text, 'disagrees'::text]))),
    CONSTRAINT study_review_context_reason_check CHECK ((reason = ANY (ARRAY['same-meaning'::text, 'different-meaning'::text, 'idiomatic'::text, 'not-this-lemma'::text, 'undefendable'::text]))),
    CONSTRAINT study_review_context_reason_agreement_check CHECK (((reason = 'same-meaning'::text) = (agreement = 'agrees'::text))),
    CONSTRAINT study_review_context_sentence_check CHECK ((btrim(sentence) <> ''::text AND btrim(target_word) <> ''::text)),
    CONSTRAINT study_review_context_agrees_check CHECK (((agreement <> 'agrees'::text) OR (btrim(gloss) <> ''::text AND btrim(sentence_translation) <> ''::text))),
    CONSTRAINT study_review_context_targets_check CHECK ((jsonb_typeof(sentence_translation_targets) = 'array'::text)),
    CONSTRAINT study_review_context_ranking_step_check CHECK ((ranking_step >= 1 AND ranking_step <= 4)),
    CONSTRAINT study_review_context_citations_check CHECK (((cardinality(cited_sense_ids) > 0) = (btrim(dictionary_pin) <> ''::text) AND cardinality(cited_entry_ids) = cardinality(cited_sense_ids)))
);

-- An occurrence is assessed once per word.
CREATE UNIQUE INDEX study_review_context_occurrence_idx
    ON public.study_review_context(owner_id, progress_id, analysis_run_id, sentence_ordinal, token_ordinal);

-- One Fluency context seeds at most one Review context.
CREATE UNIQUE INDEX study_review_context_seed_idx
    ON public.study_review_context(owner_id, seeded_from_fluency_context_id);

-- A word's contexts, oldest first.
CREATE INDEX study_review_context_progress_idx
    ON public.study_review_context(owner_id, progress_id, created_at);

-- The review log gains the kind of card shown and the Review context, if any.
-- NULL means a review logged before D1. context_kind is introducing or
-- review-context; review_context_id is set exactly when the kind is
-- review-context. The append-only trigger is untouched.
ALTER TABLE public.study_review_log
    ADD COLUMN context_kind text,
    ADD COLUMN review_context_id uuid;

ALTER TABLE public.study_review_log
    ADD CONSTRAINT study_review_log_context_fkey FOREIGN KEY (owner_id, review_context_id) REFERENCES public.study_review_context(owner_id, id),
    ADD CONSTRAINT study_review_log_context_kind_check CHECK ((context_kind IS NULL OR context_kind = ANY (ARRAY['introducing'::text, 'review-context'::text]))),
    ADD CONSTRAINT study_review_log_context_check CHECK (((context_kind = 'review-context'::text AND review_context_id IS NOT NULL) OR (context_kind IS DISTINCT FROM 'review-context'::text AND review_context_id IS NULL)));

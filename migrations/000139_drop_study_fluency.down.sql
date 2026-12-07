-- Development convenience only (ADR 0038, ADR 0070). This recreates the three
-- retired tables empty at the shape migrations 72–83 left them, with their
-- append-only trigger and function. Data is not restored, and the seed column
-- this migration dropped from study_review_context is not recreated.
--
-- Forward-only in production. A production rollback restores the pre-migration
-- backup instead.
CREATE TABLE public.study_fluency_context (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    progress_id uuid NOT NULL,
    item_kind text DEFAULT 'word'::text NOT NULL,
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
    created_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT study_fluency_context_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_fluency_context_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_fluency_context_progress_fkey FOREIGN KEY (owner_id, progress_id, item_kind) REFERENCES public.study_progress(owner_id, id, item_kind),
    CONSTRAINT study_fluency_context_item_kind_check CHECK ((item_kind = ANY (ARRAY['word'::text, 'idiom'::text]))),
    CONSTRAINT study_fluency_context_agreement_check CHECK ((agreement = ANY (ARRAY['agrees'::text, 'disagrees'::text]))),
    CONSTRAINT study_fluency_context_reason_check CHECK ((reason = ANY (ARRAY['same-meaning'::text, 'different-meaning'::text, 'idiomatic'::text, 'not-this-lemma'::text, 'undefendable'::text, 'literal-use'::text, 'ambiguous'::text]))),
    CONSTRAINT study_fluency_context_reason_agreement_check CHECK (((reason = 'same-meaning'::text) = (agreement = 'agrees'::text))),
    CONSTRAINT study_fluency_context_sentence_check CHECK ((btrim(sentence) <> ''::text AND btrim(target_word) <> ''::text)),
    CONSTRAINT study_fluency_context_agrees_check CHECK (((agreement <> 'agrees'::text) OR (btrim(gloss) <> ''::text AND btrim(sentence_translation) <> ''::text))),
    CONSTRAINT study_fluency_context_targets_check CHECK ((jsonb_typeof(sentence_translation_targets) = 'array'::text)),
    CONSTRAINT study_fluency_context_citations_check CHECK (((cardinality(cited_sense_ids) > 0) = (btrim(dictionary_pin) <> ''::text) AND cardinality(cited_entry_ids) = cardinality(cited_sense_ids)))
);

COMMENT ON COLUMN public.study_fluency_context.item_kind IS 'Kind of the Study item the context belongs to; equals the progress row''s kind';

CREATE UNIQUE INDEX study_fluency_context_occurrence_idx
    ON public.study_fluency_context(owner_id, progress_id, item_kind, analysis_run_id, sentence_ordinal, token_ordinal);

CREATE INDEX study_fluency_context_progress_idx
    ON public.study_fluency_context(owner_id, progress_id, created_at);

CREATE TABLE public.study_fluency_response (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    context_id uuid NOT NULL,
    response text NOT NULL,
    responded_at timestamptz NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT study_fluency_response_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_fluency_response_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_fluency_response_context_fkey FOREIGN KEY (owner_id, context_id) REFERENCES public.study_fluency_context(owner_id, id),
    CONSTRAINT study_fluency_response_response_check CHECK ((response = ANY (ARRAY['recognised'::text, 'not-recognised'::text])))
);

CREATE INDEX study_fluency_response_context_idx
    ON public.study_fluency_response(owner_id, context_id, responded_at);

CREATE FUNCTION public.study_fluency_response_append_only() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    RAISE EXCEPTION 'study_fluency_response is append-only';
END;
$$;

CREATE TRIGGER study_fluency_response_append_only
    BEFORE UPDATE ON public.study_fluency_response
    FOR EACH ROW EXECUTE FUNCTION public.study_fluency_response_append_only();

CREATE TABLE public.study_fluency_scan (
    owner_id uuid NOT NULL,
    progress_id uuid NOT NULL,
    exhausted_at timestamptz NOT NULL,
    CONSTRAINT study_fluency_scan_pkey PRIMARY KEY (owner_id, progress_id),
    CONSTRAINT study_fluency_scan_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_fluency_scan_progress_fkey FOREIGN KEY (owner_id, progress_id) REFERENCES public.study_progress(owner_id, id) ON DELETE CASCADE
);

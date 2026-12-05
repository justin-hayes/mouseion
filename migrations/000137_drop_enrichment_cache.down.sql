-- Development convenience only (ADR 0038, ADR 0070). This recreates the
-- enrichment_cache shape at migration 000136, its immutability trigger and the
-- trigger function. The rows the up migration discarded are not restored.
--
-- Forward-only in production. A production rollback restores the pre-migration
-- backup instead.
CREATE FUNCTION public.reject_enrichment_cache_mutation() RETURNS trigger
    LANGUAGE plpgsql
    AS $$ BEGIN RAISE EXCEPTION 'enrichment cache rows are immutable'; END; $$;

CREATE TABLE public.enrichment_cache (
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    provider text NOT NULL,
    provider_version text NOT NULL,
    translation text DEFAULT ''::text NOT NULL,
    cached_at timestamptz DEFAULT now() NOT NULL,
    sentence_hash text DEFAULT ''::text NOT NULL,
    sentence_translation text DEFAULT ''::text NOT NULL,
    sentence_translation_target text DEFAULT ''::text NOT NULL,
    target_language text DEFAULT 'en'::text NOT NULL,
    dictionary_provider_version text DEFAULT ''::text NOT NULL,
    fallback_gloss text DEFAULT ''::text NOT NULL,
    sense_selection jsonb DEFAULT '[]'::jsonb NOT NULL,
    meaning_evidence_hash text DEFAULT ''::text NOT NULL,
    sentence_translation_targets text[] DEFAULT ARRAY[]::text[] NOT NULL,
    item_kind text DEFAULT 'lemma'::text NOT NULL,
    CONSTRAINT enrichment_cache_check CHECK (((language <> ''::text) AND (canonical_lemma <> ''::text) AND (upos <> ''::text) AND (provider <> ''::text) AND (provider_version <> ''::text))),
    CONSTRAINT enrichment_cache_sense_selection_array CHECK ((jsonb_typeof(sense_selection) = 'array'::text)),
    CONSTRAINT enrichment_cache_sentence_hash_format CHECK (((sentence_hash = ''::text) OR (sentence_hash ~ '^[0-9a-f]{64}$'::text))),
    CONSTRAINT enrichment_cache_target_language_nonempty CHECK ((target_language <> ''::text)),
    CONSTRAINT enrichment_cache_translation_required CHECK ((translation <> ''::text)),
    CONSTRAINT enrichment_cache_meaning_evidence_hash_format CHECK (((meaning_evidence_hash = ''::text) OR (meaning_evidence_hash ~ '^[0-9a-f]{64}$'::text))),
    CONSTRAINT enrichment_cache_item_kind_check CHECK ((item_kind = ANY (ARRAY['lemma'::text, 'idiom'::text]))),
    CONSTRAINT enrichment_cache_pkey PRIMARY KEY (language, canonical_lemma, upos, item_kind, provider, provider_version, sentence_hash, target_language, dictionary_provider_version, meaning_evidence_hash)
);

COMMENT ON TABLE public.enrichment_cache IS 'Shared, language-scoped, immutable external enrichment results; contains no owner or source metadata';

COMMENT ON COLUMN public.enrichment_cache.sentence_hash IS 'Lowercase hex SHA-256 of conservatively normalized approved sentence text; empty for lemma-only legacy entries';

COMMENT ON COLUMN public.enrichment_cache.sentence_translation IS 'Natural translation of the complete approved example sentence; empty when unavailable';

COMMENT ON COLUMN public.enrichment_cache.sentence_translation_target IS 'Optional plain-text English word or phrase corresponding to the target in sentence_translation; provider markup is never stored';

COMMENT ON COLUMN public.enrichment_cache.target_language IS 'Explicit target language component of the immutable shared enrichment identity';

COMMENT ON COLUMN public.enrichment_cache.dictionary_provider_version IS 'Dictionary index identity used to produce the frozen card meaning candidates';

COMMENT ON COLUMN public.enrichment_cache.fallback_gloss IS 'Consent-gated external gloss used only when the frozen dictionary meaning is unavailable';

COMMENT ON COLUMN public.enrichment_cache.sense_selection IS 'Reserved durable ordered dictionary sense indices for the consented selection phase';

COMMENT ON COLUMN public.enrichment_cache.meaning_evidence_hash IS 'Lowercase SHA-256 identity of the exact ordered lexical evidence used for a contextual Gloss; empty for historical non-contextual results';

COMMENT ON COLUMN public.enrichment_cache.sentence_translation_targets IS 'Optional ordered plain-text excerpts proposed for English target alignment; markup is never stored';

COMMENT ON COLUMN public.enrichment_cache.item_kind IS 'Card kind this contextual result belongs to; part of the cache identity';

CREATE TRIGGER enrichment_cache_immutable BEFORE UPDATE ON public.enrichment_cache FOR EACH ROW EXECUTE FUNCTION public.reject_enrichment_cache_mutation();

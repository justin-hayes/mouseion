-- Development convenience only (ADR 0038, ADR 0070). This recreates the
-- retired tables empty in their shape at migration 000121; the rows the up
-- migration discarded are not restored. It also restores the Current-reading
-- snapshot column and the reading-history foreign key that pointed at the
-- retired snapshot table. The recreated snapshot table is empty, so the
-- reading-history foreign key is added NOT VALID: existing completions still
-- name snapshots that this down migration cannot restore.
--
-- Forward-only in production. A production rollback restores the pre-migration
-- backup instead.

CREATE TABLE public.cards (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    deck_id uuid NOT NULL,
    dedup_key text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    front text NOT NULL,
    back text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: deck_preparation_batch_chunk_items; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.deck_preparation_batch_chunk_items (
    owner_id uuid NOT NULL,
    preparation_id uuid NOT NULL,
    run_id uuid NOT NULL,
    chunk_id uuid NOT NULL,
    generation integer NOT NULL,
    "position" integer NOT NULL,
    ordinal integer NOT NULL,
    candidate_digest text NOT NULL,
    CONSTRAINT deck_preparation_batch_chunk_items_candidate_digest_check CHECK ((candidate_digest ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT deck_preparation_batch_chunk_items_generation_check CHECK ((generation > 0)),
    CONSTRAINT deck_preparation_batch_chunk_items_ordinal_check CHECK ((ordinal >= 0)),
    CONSTRAINT deck_preparation_batch_chunk_items_position_check CHECK (("position" >= 0))
);


--
-- Name: deck_preparation_batch_chunks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.deck_preparation_batch_chunks (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    preparation_id uuid NOT NULL,
    run_id uuid NOT NULL,
    chunk_index integer NOT NULL,
    generation integer NOT NULL,
    state text DEFAULT 'pending'::text NOT NULL,
    provider_status text,
    model text NOT NULL,
    endpoint text NOT NULL,
    split_reason text NOT NULL,
    first_ordinal integer NOT NULL,
    last_ordinal integer NOT NULL,
    input_digest text NOT NULL,
    request_count integer NOT NULL,
    input_bytes bigint NOT NULL,
    estimated_prompt_tokens bigint NOT NULL,
    completed_count integer DEFAULT 0 NOT NULL,
    failed_count integer DEFAULT 0 NOT NULL,
    expired_count integer DEFAULT 0 NOT NULL,
    input_file_id text,
    batch_id text,
    output_file_id text,
    error_file_id text,
    submission_job_id bigint,
    submission_generation integer DEFAULT 0 NOT NULL,
    submission_claim_token uuid,
    submission_claimed_at timestamp with time zone,
    submission_lease_expires_at timestamp with time zone,
    reconciliation_job_id bigint,
    reconciliation_generation integer DEFAULT 0 NOT NULL,
    reconciliation_claim_token uuid,
    reconciliation_claimed_at timestamp with time zone,
    reconciliation_lease_expires_at timestamp with time zone,
    error_class text DEFAULT ''::text NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    input_tokens bigint DEFAULT 0 NOT NULL,
    output_tokens bigint DEFAULT 0 NOT NULL,
    total_tokens bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    submitted_at timestamp with time zone,
    last_polled_at timestamp with time zone,
    provider_completed_at timestamp with time zone,
    reconciled_at timestamp with time zone,
    input_file_cleanup_state text DEFAULT 'pending'::text NOT NULL,
    output_file_cleanup_state text DEFAULT 'pending'::text NOT NULL,
    error_file_cleanup_state text DEFAULT 'pending'::text NOT NULL,
    input_file_cleanup_attempts integer DEFAULT 0 NOT NULL,
    output_file_cleanup_attempts integer DEFAULT 0 NOT NULL,
    error_file_cleanup_attempts integer DEFAULT 0 NOT NULL,
    cleanup_error_class text DEFAULT ''::text NOT NULL,
    cleanup_error_code text DEFAULT ''::text NOT NULL,
    cleanup_claim_token uuid,
    cleanup_claimed_at timestamp with time zone,
    cleanup_lease_expires_at timestamp with time zone,
    cleanup_completed_at timestamp with time zone,
    CONSTRAINT deck_preparation_batch_chunks_batch_id_check CHECK (((batch_id IS NULL) OR (batch_id <> ''::text))),
    CONSTRAINT deck_preparation_batch_chunks_check CHECK ((last_ordinal >= first_ordinal)),
    CONSTRAINT deck_preparation_batch_chunks_check1 CHECK (((total_tokens >= 0) AND (total_tokens = (input_tokens + output_tokens)))),
    CONSTRAINT deck_preparation_batch_chunks_check2 CHECK ((((completed_count + failed_count) + expired_count) <= request_count)),
    CONSTRAINT deck_preparation_batch_chunks_check3 CHECK ((((submission_claim_token IS NULL) AND (submission_claimed_at IS NULL) AND (submission_lease_expires_at IS NULL)) OR ((submission_claim_token IS NOT NULL) AND (submission_claimed_at IS NOT NULL) AND (submission_lease_expires_at > submission_claimed_at)))),
    CONSTRAINT deck_preparation_batch_chunks_check4 CHECK ((((reconciliation_claim_token IS NULL) AND (reconciliation_claimed_at IS NULL) AND (reconciliation_lease_expires_at IS NULL)) OR ((reconciliation_claim_token IS NOT NULL) AND (reconciliation_claimed_at IS NOT NULL) AND (reconciliation_lease_expires_at > reconciliation_claimed_at)))),
    CONSTRAINT deck_preparation_batch_chunks_chunk_index_check CHECK ((chunk_index >= 0)),
    CONSTRAINT deck_preparation_batch_chunks_cleanup_attempts_check CHECK (((input_file_cleanup_attempts >= 0) AND (output_file_cleanup_attempts >= 0) AND (error_file_cleanup_attempts >= 0))),
    CONSTRAINT deck_preparation_batch_chunks_cleanup_claim_check CHECK ((((cleanup_claim_token IS NULL) AND (cleanup_claimed_at IS NULL) AND (cleanup_lease_expires_at IS NULL)) OR ((cleanup_claim_token IS NOT NULL) AND (cleanup_claimed_at IS NOT NULL) AND (cleanup_lease_expires_at > cleanup_claimed_at)))),
    CONSTRAINT deck_preparation_batch_chunks_cleanup_error_check CHECK ((cleanup_error_code ~ '^[a-z0-9_.:-]{0,80}$'::text)),
    CONSTRAINT deck_preparation_batch_chunks_cleanup_states_check CHECK (((input_file_cleanup_state = ANY (ARRAY['pending'::text, 'deleted'::text, 'failed'::text, 'not_needed'::text])) AND (output_file_cleanup_state = ANY (ARRAY['pending'::text, 'deleted'::text, 'failed'::text, 'not_needed'::text])) AND (error_file_cleanup_state = ANY (ARRAY['pending'::text, 'deleted'::text, 'failed'::text, 'not_needed'::text])))),
    CONSTRAINT deck_preparation_batch_chunks_completed_count_check CHECK ((completed_count >= 0)),
    CONSTRAINT deck_preparation_batch_chunks_endpoint_check CHECK ((endpoint = '/v1/chat/completions'::text)),
    CONSTRAINT deck_preparation_batch_chunks_error_class_check CHECK ((error_class = ANY (ARRAY[''::text, 'configuration'::text, 'upload'::text, 'submission'::text, 'ambiguous_submission'::text, 'provider'::text, 'unsupported_model'::text, 'expired'::text, 'cancelled'::text, 'poll'::text, 'reconciliation'::text, 'malformed_result'::text, 'missing_result'::text, 'duplicate_result'::text, 'unknown_result'::text, 'validation'::text]))),
    CONSTRAINT deck_preparation_batch_chunks_error_code_check CHECK ((error_code ~ '^[a-z0-9_.:-]{0,80}$'::text)),
    CONSTRAINT deck_preparation_batch_chunks_error_file_id_check CHECK (((error_file_id IS NULL) OR (error_file_id <> ''::text))),
    CONSTRAINT deck_preparation_batch_chunks_estimated_prompt_tokens_check CHECK ((estimated_prompt_tokens >= 0)),
    CONSTRAINT deck_preparation_batch_chunks_expired_count_check CHECK ((expired_count >= 0)),
    CONSTRAINT deck_preparation_batch_chunks_failed_count_check CHECK ((failed_count >= 0)),
    CONSTRAINT deck_preparation_batch_chunks_first_ordinal_check CHECK ((first_ordinal >= 0)),
    CONSTRAINT deck_preparation_batch_chunks_generation_check CHECK ((generation > 0)),
    CONSTRAINT deck_preparation_batch_chunks_input_bytes_check CHECK (((input_bytes > 0) AND (input_bytes <= 209715200))),
    CONSTRAINT deck_preparation_batch_chunks_input_digest_check CHECK ((input_digest ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT deck_preparation_batch_chunks_input_file_id_check CHECK (((input_file_id IS NULL) OR (input_file_id <> ''::text))),
    CONSTRAINT deck_preparation_batch_chunks_input_tokens_check CHECK ((input_tokens >= 0)),
    CONSTRAINT deck_preparation_batch_chunks_model_check CHECK ((model <> ''::text)),
    CONSTRAINT deck_preparation_batch_chunks_output_file_id_check CHECK (((output_file_id IS NULL) OR (output_file_id <> ''::text))),
    CONSTRAINT deck_preparation_batch_chunks_output_tokens_check CHECK ((output_tokens >= 0)),
    CONSTRAINT deck_preparation_batch_chunks_provider_status_check CHECK (((provider_status IS NULL) OR (provider_status = ANY (ARRAY['validating'::text, 'in_progress'::text, 'finalizing'::text, 'completed'::text, 'failed'::text, 'expired'::text, 'cancelling'::text, 'cancelled'::text])))),
    CONSTRAINT deck_preparation_batch_chunks_reconciliation_generation_check CHECK ((reconciliation_generation >= 0)),
    CONSTRAINT deck_preparation_batch_chunks_request_count_check CHECK (((request_count > 0) AND (request_count <= 50000))),
    CONSTRAINT deck_preparation_batch_chunks_split_reason_check CHECK ((split_reason = ANY (ARRAY['run'::text, 'request_limit'::text, 'byte_limit'::text, 'token_limit'::text, 'retry'::text]))),
    CONSTRAINT deck_preparation_batch_chunks_state_check CHECK ((state = ANY (ARRAY['pending'::text, 'submitting'::text, 'submitted'::text, 'polling'::text, 'reconciling'::text, 'completed'::text, 'failed'::text, 'cancelled'::text, 'ambiguous'::text]))),
    CONSTRAINT deck_preparation_batch_chunks_submission_generation_check CHECK ((submission_generation >= 0))
);


--
-- Name: deck_preparation_manifest_items; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.deck_preparation_manifest_items (
    owner_id uuid NOT NULL,
    preparation_id uuid NOT NULL,
    run_id uuid NOT NULL,
    ordinal integer NOT NULL,
    disposition text NOT NULL,
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    source_sentence text NOT NULL,
    tested_target text NOT NULL,
    first_encounter bigint NOT NULL,
    quality_score integer NOT NULL,
    quality_reasons text[] DEFAULT '{}'::text[] NOT NULL,
    render_payload jsonb NOT NULL,
    provider text,
    provider_version text,
    sentence_hash text,
    candidate_digest text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    target_language text DEFAULT 'en'::text NOT NULL,
    quality_gdex_score double precision DEFAULT 0 NOT NULL,
    corpus_id uuid,
    sentence_ordinal bigint,
    meaning_evidence_hash text,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    headword text DEFAULT ''::text NOT NULL,
    passage_context text DEFAULT ''::text NOT NULL,
    passage_citation text DEFAULT ''::text NOT NULL,
    brownson_pin text DEFAULT ''::text NOT NULL,
    lsj_entry_id text DEFAULT ''::text NOT NULL,
    lsj_pin text DEFAULT ''::text NOT NULL,
    item_kind text DEFAULT 'lemma'::text NOT NULL,
    CONSTRAINT deck_preparation_manifest_items_candidate_digest_check CHECK ((candidate_digest ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT deck_preparation_manifest_items_canonical_lemma_check CHECK ((canonical_lemma <> ''::text)),
    CONSTRAINT deck_preparation_manifest_items_check CHECK ((((provider IS NULL) AND (provider_version IS NULL) AND (sentence_hash IS NULL)) OR ((provider IS NOT NULL) AND (provider <> ''::text) AND (provider_version IS NOT NULL) AND (provider_version <> ''::text) AND (sentence_hash IS NOT NULL) AND ((sentence_hash = ''::text) OR (sentence_hash ~ '^[0-9a-f]{64}$'::text))))),
    CONSTRAINT deck_preparation_manifest_items_check1 CHECK (((disposition = 'accepted'::text) OR ((disposition = 'quality_omitted'::text) AND (provider IS NULL) AND (provider_version IS NULL) AND (sentence_hash IS NULL)))),
    CONSTRAINT deck_preparation_manifest_items_disposition_check CHECK ((disposition = ANY (ARRAY['accepted'::text, 'quality_omitted'::text]))),
    CONSTRAINT deck_preparation_manifest_items_item_kind_check CHECK ((item_kind = ANY (ARRAY['lemma'::text, 'idiom'::text]))),
    CONSTRAINT deck_preparation_manifest_items_language_check CHECK ((language <> ''::text)),
    CONSTRAINT deck_preparation_manifest_items_meaning_evidence_hash_format CHECK (((meaning_evidence_hash IS NULL) OR (meaning_evidence_hash ~ '^[0-9a-f]{64}$'::text))),
    CONSTRAINT deck_preparation_manifest_items_ordinal_check CHECK ((ordinal >= 0)),
    CONSTRAINT deck_preparation_manifest_items_quality_gdex_score_check CHECK (((quality_gdex_score >= (0)::double precision) AND (quality_gdex_score <= (1)::double precision))),
    CONSTRAINT deck_preparation_manifest_items_quality_reasons_check CHECK (((cardinality(quality_reasons) <= 16) AND (array_position(quality_reasons, NULL::text) IS NULL) AND (quality_reasons <@ ARRAY['too short or fragmented'::text, 'too long'::text, 'usable length'::text, 'useful context window'::text, 'target not present as a word'::text, 'target present'::text, 'invalid source location'::text, 'valid source location'::text, 'complete sentence boundaries'::text, 'incomplete sentence boundaries'::text, 'structural noise or boilerplate'::text, 'no obvious structural noise'::text, 'no finite verb and subject'::text, 'target in subordinate clause'::text, 'deictic context'::text, 'named-entity density'::text, 'optimal length'::text, 'outside optimal length'::text]))),
    CONSTRAINT deck_preparation_manifest_items_quality_score_check CHECK (((quality_score >= 0) AND (quality_score <= 110))),
    CONSTRAINT deck_preparation_manifest_items_render_payload_check CHECK ((jsonb_typeof(render_payload) = 'object'::text)),
    CONSTRAINT deck_preparation_manifest_items_sentence_ordinal_check CHECK (((sentence_ordinal IS NULL) OR (sentence_ordinal >= 0))),
    CONSTRAINT deck_preparation_manifest_items_target_language_check CHECK ((target_language <> ''::text)),
    CONSTRAINT deck_preparation_manifest_items_upos_check CHECK (((upos <> ''::text) AND (upos = upper(upos))))
);


--
-- Name: COLUMN deck_preparation_manifest_items.target_language; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.deck_preparation_manifest_items.target_language IS 'Frozen target language for this manifest item cache identity';


--
-- Name: COLUMN deck_preparation_manifest_items.item_kind; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.deck_preparation_manifest_items.item_kind IS 'Frozen card kind: lemma for every vocabulary item, idiom for a dictionary-anchored multi-word idiom item';


--
-- Name: deck_preparation_manifests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.deck_preparation_manifests (
    owner_id uuid NOT NULL,
    preparation_id uuid NOT NULL,
    run_id uuid NOT NULL,
    schema_version integer NOT NULL,
    manifest_digest text NOT NULL,
    deck_name text NOT NULL,
    filename text NOT NULL,
    selected_count integer NOT NULL,
    accepted_count integer NOT NULL,
    omitted_count integer NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    idiom_overflow integer DEFAULT 0 NOT NULL,
    CONSTRAINT deck_preparation_manifests_accepted_count_check CHECK ((accepted_count >= 0)),
    CONSTRAINT deck_preparation_manifests_check CHECK ((selected_count = (accepted_count + omitted_count))),
    CONSTRAINT deck_preparation_manifests_deck_name_check CHECK ((deck_name <> ''::text)),
    CONSTRAINT deck_preparation_manifests_filename_check CHECK ((filename <> ''::text)),
    CONSTRAINT deck_preparation_manifests_idiom_overflow_check CHECK ((idiom_overflow >= 0)),
    CONSTRAINT deck_preparation_manifests_manifest_digest_check CHECK ((manifest_digest ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT deck_preparation_manifests_omitted_count_check CHECK ((omitted_count >= 0)),
    CONSTRAINT deck_preparation_manifests_schema_version_check CHECK ((schema_version > 0)),
    CONSTRAINT deck_preparation_manifests_selected_count_check CHECK ((selected_count >= 0))
);


--
-- Name: COLUMN deck_preparation_manifests.idiom_overflow; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.deck_preparation_manifests.idiom_overflow IS 'Candidate idioms left out by the per-deck idiom-card bound; not an omission';


--
-- Name: deck_preparation_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.deck_preparation_runs (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    preparation_id uuid NOT NULL,
    run_number integer NOT NULL,
    state text NOT NULL,
    translation_state text NOT NULL,
    external_translation_consent boolean NOT NULL,
    external_translation_configured boolean NOT NULL,
    context_mode text,
    provider text,
    provider_version text,
    endpoint text,
    model text,
    manifest_schema_version integer NOT NULL,
    retry_policy_version integer NOT NULL,
    max_provider_attempts integer NOT NULL,
    max_batch_generations integer NOT NULL,
    batch_max_requests integer NOT NULL,
    batch_max_bytes bigint NOT NULL,
    candidate_count integer NOT NULL,
    completed_count integer DEFAULT 0 NOT NULL,
    failed_count integer DEFAULT 0 NOT NULL,
    finalization_dispatch_generation integer DEFAULT 0 NOT NULL,
    finalization_dispatch_count integer DEFAULT 0 NOT NULL,
    finalization_job_id bigint,
    finalization_claim_token uuid,
    finalization_claimed_at timestamp with time zone,
    finalization_lease_expires_at timestamp with time zone,
    error_class text DEFAULT ''::text NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    translation_completed_at timestamp with time zone,
    completed_at timestamp with time zone,
    execution_mode text DEFAULT 'batch'::text NOT NULL,
    target_language text DEFAULT 'en'::text NOT NULL,
    render_input_version integer DEFAULT 0 NOT NULL,
    presentation_version integer DEFAULT 0 NOT NULL,
    CONSTRAINT deck_preparation_runs_batch_max_bytes_check CHECK (((batch_max_bytes > 0) AND (batch_max_bytes <= 209715200))),
    CONSTRAINT deck_preparation_runs_batch_max_requests_check CHECK (((batch_max_requests > 0) AND (batch_max_requests <= 50000))),
    CONSTRAINT deck_preparation_runs_candidate_count_check CHECK ((candidate_count >= 0)),
    CONSTRAINT deck_preparation_runs_check CHECK (((completed_count + failed_count) <= candidate_count)),
    CONSTRAINT deck_preparation_runs_check1 CHECK (((external_translation_consent AND external_translation_configured AND (context_mode IS NOT NULL) AND (context_mode = ANY (ARRAY['sentence'::text, 'lemma_only'::text])) AND (provider IS NOT NULL) AND (provider <> ''::text) AND (provider_version IS NOT NULL) AND (provider_version <> ''::text) AND (endpoint IS NOT NULL) AND (endpoint = '/v1/chat/completions'::text) AND (model IS NOT NULL) AND (model <> ''::text)) OR ((NOT (external_translation_consent AND external_translation_configured)) AND (context_mode IS NULL) AND (provider IS NULL) AND (provider_version IS NULL) AND (endpoint IS NULL) AND (model IS NULL)))),
    CONSTRAINT deck_preparation_runs_check2 CHECK ((((finalization_claim_token IS NULL) AND (finalization_claimed_at IS NULL) AND (finalization_lease_expires_at IS NULL)) OR ((finalization_claim_token IS NOT NULL) AND (finalization_claimed_at IS NOT NULL) AND (finalization_lease_expires_at > finalization_claimed_at)))),
    CONSTRAINT deck_preparation_runs_check3 CHECK ((((state = ANY (ARRAY['completed'::text, 'failed'::text, 'cancelled'::text])) AND (completed_at IS NOT NULL)) OR ((state = ANY (ARRAY['translating'::text, 'finalizing'::text])) AND (completed_at IS NULL)))),
    CONSTRAINT deck_preparation_runs_check4 CHECK ((((translation_state = 'completed'::text) AND (translation_completed_at IS NOT NULL)) OR (translation_state <> 'completed'::text))),
    CONSTRAINT deck_preparation_runs_completed_count_check CHECK ((completed_count >= 0)),
    CONSTRAINT deck_preparation_runs_error_class_check CHECK ((error_class = ANY (ARRAY[''::text, 'configuration'::text, 'identity'::text, 'orchestration'::text, 'persistence'::text, 'render'::text, 'cache'::text, 'provider'::text, 'validation'::text, 'retry_exhausted'::text, 'ambiguous_submission'::text, 'reconciliation'::text]))),
    CONSTRAINT deck_preparation_runs_error_code_check CHECK ((error_code ~ '^[a-z0-9_.:-]{0,80}$'::text)),
    CONSTRAINT deck_preparation_runs_execution_mode_check CHECK ((execution_mode = ANY (ARRAY['standard'::text, 'batch'::text]))),
    CONSTRAINT deck_preparation_runs_failed_count_check CHECK ((failed_count >= 0)),
    CONSTRAINT deck_preparation_runs_finalization_dispatch_count_check CHECK ((finalization_dispatch_count >= 0)),
    CONSTRAINT deck_preparation_runs_finalization_dispatch_generation_check CHECK ((finalization_dispatch_generation >= 0)),
    CONSTRAINT deck_preparation_runs_manifest_schema_version_check CHECK ((manifest_schema_version > 0)),
    CONSTRAINT deck_preparation_runs_max_batch_generations_check CHECK ((max_batch_generations > 0)),
    CONSTRAINT deck_preparation_runs_max_provider_attempts_check CHECK ((max_provider_attempts > 0)),
    CONSTRAINT deck_preparation_runs_presentation_version_check CHECK ((presentation_version >= 0)),
    CONSTRAINT deck_preparation_runs_render_input_version_check CHECK ((render_input_version >= 0)),
    CONSTRAINT deck_preparation_runs_retry_policy_version_check CHECK ((retry_policy_version > 0)),
    CONSTRAINT deck_preparation_runs_run_number_check CHECK ((run_number > 0)),
    CONSTRAINT deck_preparation_runs_state_check CHECK ((state = ANY (ARRAY['translating'::text, 'finalizing'::text, 'completed'::text, 'failed'::text, 'cancelled'::text]))),
    CONSTRAINT deck_preparation_runs_target_language_check CHECK ((target_language <> ''::text)),
    CONSTRAINT deck_preparation_runs_translation_state_check CHECK ((translation_state = ANY (ARRAY['pending'::text, 'running'::text, 'completed'::text, 'failed'::text, 'cancelled'::text])))
);


--
-- Name: COLUMN deck_preparation_runs.execution_mode; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.deck_preparation_runs.execution_mode IS 'Frozen prepared-deck executor mode: standard or batch';


--
-- Name: COLUMN deck_preparation_runs.target_language; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.deck_preparation_runs.target_language IS 'Frozen prepared-deck translation target language';


--
-- Name: deck_preparation_translation_outcomes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.deck_preparation_translation_outcomes (
    owner_id uuid NOT NULL,
    preparation_id uuid NOT NULL,
    run_id uuid NOT NULL,
    ordinal integer NOT NULL,
    state text NOT NULL,
    dispatch_count integer DEFAULT 0 NOT NULL,
    provider_attempt_count integer DEFAULT 0 NOT NULL,
    max_provider_attempts integer NOT NULL,
    next_attempt_at timestamp with time zone DEFAULT now() NOT NULL,
    dispatch_generation integer DEFAULT 0 NOT NULL,
    river_job_id bigint,
    claim_token uuid,
    claimed_at timestamp with time zone,
    lease_expires_at timestamp with time zone,
    terminal_at timestamp with time zone,
    error_class text DEFAULT ''::text NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    cache_hit_count integer DEFAULT 0 NOT NULL,
    provider_call_count integer DEFAULT 0 NOT NULL,
    cache_latency_ms bigint DEFAULT 0 NOT NULL,
    provider_latency_ms bigint DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    omission_reason text DEFAULT ''::text NOT NULL,
    CONSTRAINT deck_preparation_translation_outco_provider_attempt_count_check CHECK ((provider_attempt_count >= 0)),
    CONSTRAINT deck_preparation_translation_outcom_max_provider_attempts_check CHECK ((max_provider_attempts > 0)),
    CONSTRAINT deck_preparation_translation_outcomes_cache_hit_count_check CHECK ((cache_hit_count >= 0)),
    CONSTRAINT deck_preparation_translation_outcomes_cache_latency_ms_check CHECK ((cache_latency_ms >= 0)),
    CONSTRAINT deck_preparation_translation_outcomes_check CHECK ((provider_attempt_count <= max_provider_attempts)),
    CONSTRAINT deck_preparation_translation_outcomes_check1 CHECK ((((state = 'running'::text) AND (claim_token IS NOT NULL) AND (claimed_at IS NOT NULL) AND (lease_expires_at > claimed_at) AND (terminal_at IS NULL)) OR ((state = 'pending'::text) AND (claim_token IS NULL) AND (claimed_at IS NULL) AND (lease_expires_at IS NULL) AND (terminal_at IS NULL)) OR ((state = ANY (ARRAY['completed'::text, 'failed'::text, 'cancelled'::text])) AND (claim_token IS NULL) AND (claimed_at IS NULL) AND (lease_expires_at IS NULL) AND (terminal_at IS NOT NULL)))),
    CONSTRAINT deck_preparation_translation_outcomes_dispatch_count_check CHECK ((dispatch_count >= 0)),
    CONSTRAINT deck_preparation_translation_outcomes_dispatch_generation_check CHECK ((dispatch_generation >= 0)),
    CONSTRAINT deck_preparation_translation_outcomes_error_class_check CHECK ((error_class = ANY (ARRAY[''::text, 'cache'::text, 'provider'::text, 'rate_limit'::text, 'provider_5xx'::text, 'timeout'::text, 'cancellation'::text, 'validation'::text, 'identity'::text, 'retry_exhausted'::text, 'malformed_result'::text, 'missing_result'::text, 'duplicate_result'::text, 'unknown_result'::text, 'expired'::text, 'orchestration'::text]))),
    CONSTRAINT deck_preparation_translation_outcomes_error_code_check CHECK ((error_code ~ '^[a-z0-9_.:-]{0,80}$'::text)),
    CONSTRAINT deck_preparation_translation_outcomes_omission_reason_check CHECK (((char_length(omission_reason) <= 200) AND (omission_reason !~ '[<>]'::text))),
    CONSTRAINT deck_preparation_translation_outcomes_omission_state_check CHECK (((omission_reason = ''::text) OR ((state = 'completed'::text) AND (error_class = ''::text) AND (error_code = ''::text)))),
    CONSTRAINT deck_preparation_translation_outcomes_provider_call_count_check CHECK ((provider_call_count >= 0)),
    CONSTRAINT deck_preparation_translation_outcomes_provider_latency_ms_check CHECK ((provider_latency_ms >= 0)),
    CONSTRAINT deck_preparation_translation_outcomes_state_check CHECK ((state = ANY (ARRAY['pending'::text, 'running'::text, 'completed'::text, 'failed'::text, 'cancelled'::text])))
);


--
-- Name: COLUMN deck_preparation_translation_outcomes.omission_reason; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.deck_preparation_translation_outcomes.omission_reason IS 'Validated bounded explanation for a model-confirmed unresolved target meaning; empty for every retryable or failed provider outcome';


--
-- Name: deck_preparation_vocabulary; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.deck_preparation_vocabulary (
    owner_id uuid NOT NULL,
    deck_preparation_id uuid NOT NULL,
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    generated_at timestamp with time zone NOT NULL,
    graduated_at timestamp with time zone,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    headword text DEFAULT ''::text NOT NULL
);


--
-- Name: deck_preparations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.deck_preparations (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    source_material_id uuid NOT NULL,
    state text DEFAULT 'queued'::text NOT NULL,
    artifact bytea,
    filename text NOT NULL,
    deck_name text NOT NULL,
    content_hash text NOT NULL,
    total_cards integer DEFAULT 0 NOT NULL,
    cards_with_english integer DEFAULT 0 NOT NULL,
    cards_with_contextual_sentence_translations integer DEFAULT 0 NOT NULL,
    quality_omissions integer DEFAULT 0 NOT NULL,
    error text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    started_at timestamp with time zone,
    completed_at timestamp with time zone,
    analysis_run_id uuid,
    current_run_id uuid,
    studying_at timestamp with time zone,
    reviewed_at timestamp with time zone,
    graduated_at timestamp with time zone,
    released_at timestamp with time zone,
    book_id uuid,
    retired_at timestamp with time zone,
    cards_with_fallback_gloss integer DEFAULT 0 NOT NULL,
    render_input_version integer DEFAULT 0 NOT NULL,
    presentation_version integer DEFAULT 0 NOT NULL,
    deck_revision integer DEFAULT 1 NOT NULL,
    goal_snapshot_id uuid,
    evidence_assisted_provider_pass boolean DEFAULT false NOT NULL,
    CONSTRAINT deck_preparations_cards_with_contextual_sentence_translat_check CHECK ((cards_with_contextual_sentence_translations >= 0)),
    CONSTRAINT deck_preparations_cards_with_english_check CHECK ((cards_with_english >= 0)),
    CONSTRAINT deck_preparations_cards_with_fallback_gloss_check CHECK ((cards_with_fallback_gloss <= total_cards)),
    CONSTRAINT deck_preparations_cards_with_fallback_gloss_nonnegative_check CHECK ((cards_with_fallback_gloss >= 0)),
    CONSTRAINT deck_preparations_check CHECK ((((state = 'ready'::text) AND (artifact IS NOT NULL) AND (octet_length(artifact) > 0) AND (completed_at IS NOT NULL)) OR ((state <> 'ready'::text) AND (artifact IS NULL)))),
    CONSTRAINT deck_preparations_check1 CHECK ((cards_with_english <= total_cards)),
    CONSTRAINT deck_preparations_check2 CHECK ((cards_with_contextual_sentence_translations <= total_cards)),
    CONSTRAINT deck_preparations_deck_revision_check CHECK ((deck_revision > 0)),
    CONSTRAINT deck_preparations_presentation_version_check CHECK ((presentation_version >= 0)),
    CONSTRAINT deck_preparations_quality_omissions_check CHECK ((quality_omissions >= 0)),
    CONSTRAINT deck_preparations_render_input_version_check CHECK ((render_input_version >= 0)),
    CONSTRAINT deck_preparations_state_check CHECK ((state = ANY (ARRAY['queued'::text, 'preparing'::text, 'ready'::text, 'failed'::text, 'cancelled'::text]))),
    CONSTRAINT deck_preparations_total_cards_check CHECK ((total_cards >= 0))
);


--
-- Name: decks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.decks (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    language text NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: generated_vocabulary; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.generated_vocabulary (
    owner_id uuid NOT NULL,
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    first_deck_id uuid NOT NULL,
    first_source_material_id uuid,
    first_generated_at timestamp with time zone DEFAULT now() NOT NULL,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    headword text DEFAULT ''::text NOT NULL
);


--
-- Name: known_vocabulary; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.known_vocabulary (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    completion_book_id uuid,
    completion_at timestamp with time zone,
    completion_goal_snapshot_id uuid,
    completion_source_material_id uuid,
    completion_analysis_run_id uuid,
    completion_content_revision_id uuid,
    completion_content_snapshot_id uuid,
    completion_corpus_id uuid,
    completion_deck_preparation_id uuid,
    generated_first_deck_id uuid,
    generated_first_source_material_id uuid,
    generated_first_at timestamp with time zone,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    headword text DEFAULT ''::text NOT NULL,
    CONSTRAINT known_vocabulary_completion_provenance_consistent CHECK ((((completion_book_id IS NULL) AND (completion_at IS NULL) AND (completion_goal_snapshot_id IS NULL) AND (completion_source_material_id IS NULL) AND (completion_analysis_run_id IS NULL) AND (completion_content_revision_id IS NULL) AND (completion_content_snapshot_id IS NULL) AND (completion_corpus_id IS NULL) AND (completion_deck_preparation_id IS NULL) AND (generated_first_deck_id IS NULL) AND (generated_first_source_material_id IS NULL) AND (generated_first_at IS NULL)) OR ((completion_book_id IS NOT NULL) AND (completion_at IS NOT NULL) AND (completion_goal_snapshot_id IS NOT NULL) AND (completion_source_material_id IS NOT NULL) AND (completion_analysis_run_id IS NOT NULL) AND (completion_content_revision_id IS NOT NULL) AND (completion_content_snapshot_id IS NOT NULL) AND (completion_corpus_id IS NOT NULL))))
);


--
-- Name: occurrence_lemma_review_flags; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.occurrence_lemma_review_flags (
    owner_id uuid NOT NULL,
    book_id uuid NOT NULL,
    corpus_id uuid NOT NULL,
    analysis_run_id uuid NOT NULL,
    source_document_id text NOT NULL,
    start_offset bigint NOT NULL,
    end_offset bigint NOT NULL,
    reason text NOT NULL,
    evidence_provenance jsonb NOT NULL,
    resolution text,
    flagged_at timestamp with time zone DEFAULT now() NOT NULL,
    resolved_at timestamp with time zone,
    CONSTRAINT occurrence_lemma_review_flags_provenance_check CHECK ((jsonb_typeof(evidence_provenance) = 'object'::text)),
    CONSTRAINT occurrence_lemma_review_flags_reason_check CHECK ((btrim(reason) <> ''::text)),
    CONSTRAINT occurrence_lemma_review_flags_resolution_check CHECK (((resolution IS NULL) OR (resolution = ANY (ARRAY['keep'::text, 'correct'::text, 'exclude'::text])))),
    CONSTRAINT occurrence_lemma_review_flags_resolution_time_check CHECK (((resolution IS NULL) = (resolved_at IS NULL))),
    CONSTRAINT occurrence_lemma_review_flags_span_check CHECK ((end_offset > start_offset))
);


--
-- Name: primary_goal_snapshot_vocabulary; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.primary_goal_snapshot_vocabulary (
    owner_id uuid NOT NULL,
    snapshot_id uuid NOT NULL,
    corpus_id text NOT NULL,
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    occurrence_count integer NOT NULL,
    observed_forms jsonb NOT NULL,
    eligible_sentence_refs jsonb NOT NULL,
    provenance jsonb NOT NULL,
    first_encounter bigint DEFAULT '9223372036854775807'::bigint NOT NULL,
    selected_at timestamp with time zone DEFAULT now() NOT NULL,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    headword text DEFAULT ''::text NOT NULL,
    CONSTRAINT primary_goal_snapshot_vocabulary_occurrence_check CHECK ((occurrence_count > 0))
);


--
-- Name: primary_goal_snapshots; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.primary_goal_snapshots (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    language text NOT NULL,
    book_id uuid NOT NULL,
    source_material_id uuid NOT NULL,
    analysis_run_id uuid NOT NULL,
    content_revision_id uuid NOT NULL,
    content_snapshot_id uuid NOT NULL,
    corpus_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    released_at timestamp with time zone,
    CONSTRAINT primary_goal_snapshots_language_nonempty CHECK ((btrim(language) <> ''::text))
);


--
-- Name: cards cards_owner_id_dedup_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.cards
    ADD CONSTRAINT cards_owner_id_dedup_key_key UNIQUE (owner_id, dedup_key);


--
-- Name: cards cards_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.cards
    ADD CONSTRAINT cards_pkey PRIMARY KEY (id);


--
-- Name: deck_preparation_batch_chunk_items deck_preparation_batch_chunk_item_run_id_generation_ordinal_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_batch_chunk_items
    ADD CONSTRAINT deck_preparation_batch_chunk_item_run_id_generation_ordinal_key UNIQUE (run_id, generation, ordinal);


--
-- Name: deck_preparation_batch_chunk_items deck_preparation_batch_chunk_items_chunk_id_ordinal_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_batch_chunk_items
    ADD CONSTRAINT deck_preparation_batch_chunk_items_chunk_id_ordinal_key UNIQUE (chunk_id, ordinal);


--
-- Name: deck_preparation_batch_chunk_items deck_preparation_batch_chunk_items_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_batch_chunk_items
    ADD CONSTRAINT deck_preparation_batch_chunk_items_pkey PRIMARY KEY (chunk_id, "position");


--
-- Name: deck_preparation_batch_chunks deck_preparation_batch_chunks_owner_id_preparation_id_run__key1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_batch_chunks
    ADD CONSTRAINT deck_preparation_batch_chunks_owner_id_preparation_id_run__key1 UNIQUE (owner_id, preparation_id, run_id, id, generation);


--
-- Name: deck_preparation_batch_chunks deck_preparation_batch_chunks_owner_id_preparation_id_run_i_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_batch_chunks
    ADD CONSTRAINT deck_preparation_batch_chunks_owner_id_preparation_id_run_i_key UNIQUE (owner_id, preparation_id, run_id, id);


--
-- Name: deck_preparation_batch_chunks deck_preparation_batch_chunks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_batch_chunks
    ADD CONSTRAINT deck_preparation_batch_chunks_pkey PRIMARY KEY (id);


--
-- Name: deck_preparation_batch_chunks deck_preparation_batch_chunks_run_id_generation_chunk_index_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_batch_chunks
    ADD CONSTRAINT deck_preparation_batch_chunks_run_id_generation_chunk_index_key UNIQUE (run_id, generation, chunk_index);


--
-- Name: deck_preparation_manifest_items deck_preparation_manifest_ite_owner_id_preparation_id_run__key1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_manifest_items
    ADD CONSTRAINT deck_preparation_manifest_ite_owner_id_preparation_id_run__key1 UNIQUE (owner_id, preparation_id, run_id, ordinal, candidate_digest);


--
-- Name: deck_preparation_manifest_items deck_preparation_manifest_ite_owner_id_preparation_id_run_i_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_manifest_items
    ADD CONSTRAINT deck_preparation_manifest_ite_owner_id_preparation_id_run_i_key UNIQUE (owner_id, preparation_id, run_id, ordinal);


--
-- Name: deck_preparation_manifest_items deck_preparation_manifest_items_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_manifest_items
    ADD CONSTRAINT deck_preparation_manifest_items_pkey PRIMARY KEY (run_id, ordinal);


--
-- Name: deck_preparation_manifest_items deck_preparation_manifest_items_run_id_candidate_digest_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_manifest_items
    ADD CONSTRAINT deck_preparation_manifest_items_run_id_candidate_digest_key UNIQUE (run_id, candidate_digest);


--
-- Name: deck_preparation_manifests deck_preparation_manifests_owner_id_preparation_id_run_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_manifests
    ADD CONSTRAINT deck_preparation_manifests_owner_id_preparation_id_run_id_key UNIQUE (owner_id, preparation_id, run_id);


--
-- Name: deck_preparation_manifests deck_preparation_manifests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_manifests
    ADD CONSTRAINT deck_preparation_manifests_pkey PRIMARY KEY (run_id);


--
-- Name: deck_preparation_runs deck_preparation_runs_owner_id_preparation_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_runs
    ADD CONSTRAINT deck_preparation_runs_owner_id_preparation_id_id_key UNIQUE (owner_id, preparation_id, id);


--
-- Name: deck_preparation_runs deck_preparation_runs_owner_id_preparation_id_run_number_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_runs
    ADD CONSTRAINT deck_preparation_runs_owner_id_preparation_id_run_number_key UNIQUE (owner_id, preparation_id, run_number);


--
-- Name: deck_preparation_runs deck_preparation_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_runs
    ADD CONSTRAINT deck_preparation_runs_pkey PRIMARY KEY (id);


--
-- Name: deck_preparation_translation_outcomes deck_preparation_translation__owner_id_preparation_id_run_i_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_translation_outcomes
    ADD CONSTRAINT deck_preparation_translation__owner_id_preparation_id_run_i_key UNIQUE (owner_id, preparation_id, run_id, ordinal);


--
-- Name: deck_preparation_translation_outcomes deck_preparation_translation_outcomes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_translation_outcomes
    ADD CONSTRAINT deck_preparation_translation_outcomes_pkey PRIMARY KEY (run_id, ordinal);


--
-- Name: deck_preparation_vocabulary deck_preparation_vocabulary_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_vocabulary
    ADD CONSTRAINT deck_preparation_vocabulary_pkey PRIMARY KEY (owner_id, deck_preparation_id, language, canonical_lemma, upos, lexical_discriminator);


--
-- Name: deck_preparations deck_preparations_owner_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparations
    ADD CONSTRAINT deck_preparations_owner_id_id_key UNIQUE (owner_id, id);


--
-- Name: deck_preparations deck_preparations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparations
    ADD CONSTRAINT deck_preparations_pkey PRIMARY KEY (id);


--
-- Name: decks decks_owner_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decks
    ADD CONSTRAINT decks_owner_id_id_key UNIQUE (owner_id, id);


--
-- Name: decks decks_owner_id_language_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decks
    ADD CONSTRAINT decks_owner_id_language_name_key UNIQUE (owner_id, language, name);


--
-- Name: decks decks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decks
    ADD CONSTRAINT decks_pkey PRIMARY KEY (id);


--
-- Name: generated_vocabulary generated_vocabulary_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generated_vocabulary
    ADD CONSTRAINT generated_vocabulary_pkey PRIMARY KEY (owner_id, language, canonical_lemma, upos, lexical_discriminator);


--
-- Name: known_vocabulary known_vocabulary_owner_id_language_canonical_lemma_upos_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.known_vocabulary
    ADD CONSTRAINT known_vocabulary_owner_id_language_canonical_lemma_upos_key UNIQUE (owner_id, language, canonical_lemma, upos, lexical_discriminator);


--
-- Name: known_vocabulary known_vocabulary_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.known_vocabulary
    ADD CONSTRAINT known_vocabulary_pkey PRIMARY KEY (id);


--
-- Name: occurrence_lemma_review_flags occurrence_lemma_review_flags_owner_book_analysis_span_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.occurrence_lemma_review_flags
    ADD CONSTRAINT occurrence_lemma_review_flags_owner_book_analysis_span_key PRIMARY KEY (owner_id, book_id, analysis_run_id, source_document_id, start_offset, end_offset);


--
-- Name: primary_goal_snapshot_vocabulary primary_goal_snapshot_vocabulary_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.primary_goal_snapshot_vocabulary
    ADD CONSTRAINT primary_goal_snapshot_vocabulary_pkey PRIMARY KEY (owner_id, snapshot_id, language, canonical_lemma, upos, lexical_discriminator);


--
-- Name: primary_goal_snapshots primary_goal_snapshots_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.primary_goal_snapshots
    ADD CONSTRAINT primary_goal_snapshots_pkey PRIMARY KEY (owner_id, id);


--
-- Name: deck_preparation_batch_chunks_batch_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX deck_preparation_batch_chunks_batch_id_idx ON public.deck_preparation_batch_chunks USING btree (batch_id) WHERE (batch_id IS NOT NULL);


--
-- Name: deck_preparation_batch_chunks_cleanup_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX deck_preparation_batch_chunks_cleanup_idx ON public.deck_preparation_batch_chunks USING btree (cleanup_completed_at, updated_at) WHERE ((state = ANY (ARRAY['completed'::text, 'cancelled'::text])) AND ((input_file_cleanup_state = ANY (ARRAY['pending'::text, 'failed'::text])) OR (output_file_cleanup_state = ANY (ARRAY['pending'::text, 'failed'::text])) OR (error_file_cleanup_state = ANY (ARRAY['pending'::text, 'failed'::text]))));


--
-- Name: deck_preparation_batch_chunks_input_file_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX deck_preparation_batch_chunks_input_file_id_idx ON public.deck_preparation_batch_chunks USING btree (input_file_id) WHERE (input_file_id IS NOT NULL);


--
-- Name: deck_preparation_batch_chunks_reconciliation_lease_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX deck_preparation_batch_chunks_reconciliation_lease_idx ON public.deck_preparation_batch_chunks USING btree (reconciliation_lease_expires_at) WHERE (reconciliation_claim_token IS NOT NULL);


--
-- Name: deck_preparation_batch_chunks_run_state_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX deck_preparation_batch_chunks_run_state_idx ON public.deck_preparation_batch_chunks USING btree (run_id, state, generation, chunk_index);


--
-- Name: deck_preparation_batch_chunks_submission_lease_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX deck_preparation_batch_chunks_submission_lease_idx ON public.deck_preparation_batch_chunks USING btree (submission_lease_expires_at) WHERE (submission_claim_token IS NOT NULL);


--
-- Name: deck_preparation_outcomes_pending_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX deck_preparation_outcomes_pending_idx ON public.deck_preparation_translation_outcomes USING btree (next_attempt_at) WHERE (state = 'pending'::text);


--
-- Name: deck_preparation_outcomes_river_job_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX deck_preparation_outcomes_river_job_idx ON public.deck_preparation_translation_outcomes USING btree (river_job_id) WHERE (river_job_id IS NOT NULL);


--
-- Name: deck_preparation_outcomes_run_state_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX deck_preparation_outcomes_run_state_idx ON public.deck_preparation_translation_outcomes USING btree (run_id, state);


--
-- Name: deck_preparation_outcomes_running_lease_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX deck_preparation_outcomes_running_lease_idx ON public.deck_preparation_translation_outcomes USING btree (lease_expires_at) WHERE (state = 'running'::text);


--
-- Name: deck_preparation_runs_finalizer_lease_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX deck_preparation_runs_finalizer_lease_idx ON public.deck_preparation_runs USING btree (finalization_lease_expires_at) WHERE (finalization_claim_token IS NOT NULL);


--
-- Name: deck_preparation_runs_owner_history_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX deck_preparation_runs_owner_history_idx ON public.deck_preparation_runs USING btree (owner_id, preparation_id, run_number DESC);


--
-- Name: deck_preparation_runs_stuck_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX deck_preparation_runs_stuck_idx ON public.deck_preparation_runs USING btree (state, updated_at) WHERE (state = ANY (ARRAY['translating'::text, 'finalizing'::text]));


--
-- Name: deck_preparation_vocabulary_owner_identity_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX deck_preparation_vocabulary_owner_identity_idx ON public.deck_preparation_vocabulary USING btree (owner_id, language, canonical_lemma, upos, lexical_discriminator);


--
-- Name: deck_preparations_analysis_identity; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX deck_preparations_analysis_identity ON public.deck_preparations USING btree (owner_id, source_material_id, analysis_run_id) WHERE ((analysis_run_id IS NOT NULL) AND (retired_at IS NULL));


--
-- Name: deck_preparations_legacy_identity; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX deck_preparations_legacy_identity ON public.deck_preparations USING btree (owner_id, source_material_id, content_hash) WHERE ((book_id IS NULL) AND (analysis_run_id IS NULL));


--
-- Name: deck_preparations_one_current_per_book; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX deck_preparations_one_current_per_book ON public.deck_preparations USING btree (owner_id, book_id) WHERE ((book_id IS NOT NULL) AND (retired_at IS NULL));


--
-- Name: deck_preparations_owner_book_state; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX deck_preparations_owner_book_state ON public.deck_preparations USING btree (owner_id, book_id, state) WHERE (book_id IS NOT NULL);


--
-- Name: deck_preparations_owner_updated_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX deck_preparations_owner_updated_idx ON public.deck_preparations USING btree (owner_id, updated_at DESC);


--
-- Name: occurrence_lemma_review_flags_unresolved_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX occurrence_lemma_review_flags_unresolved_idx ON public.occurrence_lemma_review_flags USING btree (owner_id, book_id, analysis_run_id) WHERE (resolution IS NULL);


--
-- Name: deck_preparation_batch_chunk_items deck_preparation_batch_chunk_items_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER deck_preparation_batch_chunk_items_immutable BEFORE UPDATE ON public.deck_preparation_batch_chunk_items FOR EACH ROW EXECUTE FUNCTION public.reject_deck_preparation_manifest_mutation();


--
-- Name: deck_preparation_batch_chunks deck_preparation_batch_chunks_identity_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER deck_preparation_batch_chunks_identity_immutable BEFORE UPDATE ON public.deck_preparation_batch_chunks FOR EACH ROW EXECUTE FUNCTION public.reject_deck_preparation_batch_chunk_identity_mutation();


--
-- Name: deck_preparation_manifest_items deck_preparation_manifest_items_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER deck_preparation_manifest_items_immutable BEFORE UPDATE ON public.deck_preparation_manifest_items FOR EACH ROW EXECUTE FUNCTION public.reject_deck_preparation_manifest_mutation();


--
-- Name: deck_preparation_manifests deck_preparation_manifests_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER deck_preparation_manifests_immutable BEFORE UPDATE ON public.deck_preparation_manifests FOR EACH ROW EXECUTE FUNCTION public.reject_deck_preparation_manifest_mutation();


--
-- Name: deck_preparation_runs deck_preparation_runs_identity_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER deck_preparation_runs_identity_immutable BEFORE UPDATE ON public.deck_preparation_runs FOR EACH ROW EXECUTE FUNCTION public.reject_deck_preparation_run_identity_mutation();


--
-- Name: cards cards_owner_id_deck_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.cards
    ADD CONSTRAINT cards_owner_id_deck_id_fkey FOREIGN KEY (owner_id, deck_id) REFERENCES public.decks(owner_id, id) ON DELETE CASCADE;


--
-- Name: cards cards_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.cards
    ADD CONSTRAINT cards_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: deck_preparation_batch_chunk_items deck_preparation_batch_chunk__owner_id_preparation_id_run__fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_batch_chunk_items
    ADD CONSTRAINT deck_preparation_batch_chunk__owner_id_preparation_id_run__fkey FOREIGN KEY (owner_id, preparation_id, run_id, chunk_id, generation) REFERENCES public.deck_preparation_batch_chunks(owner_id, preparation_id, run_id, id, generation) ON DELETE CASCADE;


--
-- Name: deck_preparation_batch_chunk_items deck_preparation_batch_chunk_owner_id_preparation_id_run__fkey1; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_batch_chunk_items
    ADD CONSTRAINT deck_preparation_batch_chunk_owner_id_preparation_id_run__fkey1 FOREIGN KEY (owner_id, preparation_id, run_id, ordinal, candidate_digest) REFERENCES public.deck_preparation_manifest_items(owner_id, preparation_id, run_id, ordinal, candidate_digest) ON DELETE CASCADE;


--
-- Name: deck_preparation_batch_chunks deck_preparation_batch_chunks_owner_id_preparation_id_run__fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_batch_chunks
    ADD CONSTRAINT deck_preparation_batch_chunks_owner_id_preparation_id_run__fkey FOREIGN KEY (owner_id, preparation_id, run_id) REFERENCES public.deck_preparation_runs(owner_id, preparation_id, id) ON DELETE CASCADE;


--
-- Name: deck_preparation_manifest_items deck_preparation_manifest_ite_owner_id_preparation_id_run__fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_manifest_items
    ADD CONSTRAINT deck_preparation_manifest_ite_owner_id_preparation_id_run__fkey FOREIGN KEY (owner_id, preparation_id, run_id) REFERENCES public.deck_preparation_manifests(owner_id, preparation_id, run_id) ON DELETE CASCADE;


--
-- Name: deck_preparation_manifests deck_preparation_manifests_owner_id_preparation_id_run_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_manifests
    ADD CONSTRAINT deck_preparation_manifests_owner_id_preparation_id_run_id_fkey FOREIGN KEY (owner_id, preparation_id, run_id) REFERENCES public.deck_preparation_runs(owner_id, preparation_id, id) ON DELETE CASCADE;


--
-- Name: deck_preparation_runs deck_preparation_runs_owner_id_preparation_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_runs
    ADD CONSTRAINT deck_preparation_runs_owner_id_preparation_id_fkey FOREIGN KEY (owner_id, preparation_id) REFERENCES public.deck_preparations(owner_id, id) ON DELETE CASCADE;


--
-- Name: deck_preparation_translation_outcomes deck_preparation_translation__owner_id_preparation_id_run__fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_translation_outcomes
    ADD CONSTRAINT deck_preparation_translation__owner_id_preparation_id_run__fkey FOREIGN KEY (owner_id, preparation_id, run_id, ordinal) REFERENCES public.deck_preparation_manifest_items(owner_id, preparation_id, run_id, ordinal) ON DELETE CASCADE;


--
-- Name: deck_preparation_vocabulary deck_preparation_vocabulary_owner_id_deck_preparation_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_vocabulary
    ADD CONSTRAINT deck_preparation_vocabulary_owner_id_deck_preparation_id_fkey FOREIGN KEY (owner_id, deck_preparation_id) REFERENCES public.deck_preparations(owner_id, id) ON DELETE CASCADE;


--
-- Name: deck_preparation_vocabulary deck_preparation_vocabulary_owner_id_language_canonical_le_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparation_vocabulary
    ADD CONSTRAINT deck_preparation_vocabulary_owner_id_language_canonical_le_fkey FOREIGN KEY (owner_id, language, canonical_lemma, upos, lexical_discriminator) REFERENCES public.generated_vocabulary(owner_id, language, canonical_lemma, upos, lexical_discriminator);


--
-- Name: deck_preparations deck_preparations_analysis_run_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparations
    ADD CONSTRAINT deck_preparations_analysis_run_fkey FOREIGN KEY (owner_id, analysis_run_id, source_material_id) REFERENCES public.analysis_runs(owner_id, id, source_material_id);


--
-- Name: deck_preparations deck_preparations_book_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparations
    ADD CONSTRAINT deck_preparations_book_fkey FOREIGN KEY (owner_id, book_id) REFERENCES public.books(owner_id, id) ON DELETE CASCADE;


--
-- Name: deck_preparations deck_preparations_current_run_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparations
    ADD CONSTRAINT deck_preparations_current_run_fkey FOREIGN KEY (owner_id, id, current_run_id) REFERENCES public.deck_preparation_runs(owner_id, preparation_id, id);


--
-- Name: deck_preparations deck_preparations_goal_snapshot_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparations
    ADD CONSTRAINT deck_preparations_goal_snapshot_fkey FOREIGN KEY (owner_id, goal_snapshot_id) REFERENCES public.primary_goal_snapshots(owner_id, id);


--
-- Name: deck_preparations deck_preparations_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparations
    ADD CONSTRAINT deck_preparations_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: deck_preparations deck_preparations_owner_id_source_material_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deck_preparations
    ADD CONSTRAINT deck_preparations_owner_id_source_material_id_fkey FOREIGN KEY (owner_id, source_material_id) REFERENCES public.source_materials(owner_id, id) ON DELETE CASCADE;


--
-- Name: decks decks_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decks
    ADD CONSTRAINT decks_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: generated_vocabulary generated_vocabulary_owner_id_first_deck_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generated_vocabulary
    ADD CONSTRAINT generated_vocabulary_owner_id_first_deck_id_fkey FOREIGN KEY (owner_id, first_deck_id) REFERENCES public.decks(owner_id, id);


--
-- Name: generated_vocabulary generated_vocabulary_owner_id_first_source_material_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generated_vocabulary
    ADD CONSTRAINT generated_vocabulary_owner_id_first_source_material_id_fkey FOREIGN KEY (owner_id, first_source_material_id) REFERENCES public.source_materials(owner_id, id) ON DELETE SET NULL (first_source_material_id);


--
-- Name: generated_vocabulary generated_vocabulary_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generated_vocabulary
    ADD CONSTRAINT generated_vocabulary_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: known_vocabulary known_vocabulary_completion_analysis_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.known_vocabulary
    ADD CONSTRAINT known_vocabulary_completion_analysis_fkey FOREIGN KEY (owner_id, completion_analysis_run_id, completion_source_material_id) REFERENCES public.analysis_runs(owner_id, id, source_material_id);


--
-- Name: known_vocabulary known_vocabulary_completion_book_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.known_vocabulary
    ADD CONSTRAINT known_vocabulary_completion_book_fkey FOREIGN KEY (owner_id, completion_book_id) REFERENCES public.books(owner_id, id);


--
-- Name: known_vocabulary known_vocabulary_completion_corpus_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.known_vocabulary
    ADD CONSTRAINT known_vocabulary_completion_corpus_fkey FOREIGN KEY (owner_id, completion_corpus_id) REFERENCES public.corpora(owner_id, id);


--
-- Name: known_vocabulary known_vocabulary_completion_deck_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.known_vocabulary
    ADD CONSTRAINT known_vocabulary_completion_deck_fkey FOREIGN KEY (owner_id, completion_deck_preparation_id) REFERENCES public.deck_preparations(owner_id, id);


--
-- Name: known_vocabulary known_vocabulary_completion_revision_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.known_vocabulary
    ADD CONSTRAINT known_vocabulary_completion_revision_fkey FOREIGN KEY (owner_id, completion_source_material_id, completion_content_revision_id) REFERENCES public.source_content_revisions(owner_id, source_material_id, revision_id);


--
-- Name: known_vocabulary known_vocabulary_completion_snapshot_content_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.known_vocabulary
    ADD CONSTRAINT known_vocabulary_completion_snapshot_content_fkey FOREIGN KEY (owner_id, completion_source_material_id, completion_content_snapshot_id) REFERENCES public.source_material_unit_snapshots(owner_id, source_material_id, snapshot_id);


--
-- Name: known_vocabulary known_vocabulary_completion_snapshot_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.known_vocabulary
    ADD CONSTRAINT known_vocabulary_completion_snapshot_fkey FOREIGN KEY (owner_id, completion_goal_snapshot_id) REFERENCES public.primary_goal_snapshots(owner_id, id);


--
-- Name: known_vocabulary known_vocabulary_completion_source_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.known_vocabulary
    ADD CONSTRAINT known_vocabulary_completion_source_fkey FOREIGN KEY (owner_id, completion_source_material_id) REFERENCES public.source_materials(owner_id, id);


--
-- Name: known_vocabulary known_vocabulary_generated_deck_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.known_vocabulary
    ADD CONSTRAINT known_vocabulary_generated_deck_fkey FOREIGN KEY (owner_id, generated_first_deck_id) REFERENCES public.decks(owner_id, id);


--
-- Name: known_vocabulary known_vocabulary_generated_source_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.known_vocabulary
    ADD CONSTRAINT known_vocabulary_generated_source_fkey FOREIGN KEY (owner_id, generated_first_source_material_id) REFERENCES public.source_materials(owner_id, id);


--
-- Name: known_vocabulary known_vocabulary_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.known_vocabulary
    ADD CONSTRAINT known_vocabulary_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: occurrence_lemma_review_flags occurrence_lemma_review_flags_book_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.occurrence_lemma_review_flags
    ADD CONSTRAINT occurrence_lemma_review_flags_book_fkey FOREIGN KEY (owner_id, book_id) REFERENCES public.books(owner_id, id) ON DELETE CASCADE;


--
-- Name: occurrence_lemma_review_flags occurrence_lemma_review_flags_corpus_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.occurrence_lemma_review_flags
    ADD CONSTRAINT occurrence_lemma_review_flags_corpus_fkey FOREIGN KEY (owner_id, corpus_id, analysis_run_id) REFERENCES public.corpora(owner_id, id, analysis_run_id) ON DELETE CASCADE;


--
-- Name: primary_goal_snapshot_vocabulary primary_goal_snapshot_vocabulary_snapshot_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.primary_goal_snapshot_vocabulary
    ADD CONSTRAINT primary_goal_snapshot_vocabulary_snapshot_fkey FOREIGN KEY (owner_id, snapshot_id) REFERENCES public.primary_goal_snapshots(owner_id, id) ON DELETE CASCADE;


--
-- Name: primary_goal_snapshots primary_goal_snapshots_analysis_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.primary_goal_snapshots
    ADD CONSTRAINT primary_goal_snapshots_analysis_fkey FOREIGN KEY (owner_id, analysis_run_id, source_material_id) REFERENCES public.analysis_runs(owner_id, id, source_material_id) ON DELETE CASCADE;


--
-- Name: primary_goal_snapshots primary_goal_snapshots_book_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.primary_goal_snapshots
    ADD CONSTRAINT primary_goal_snapshots_book_fkey FOREIGN KEY (owner_id, book_id) REFERENCES public.books(owner_id, id) ON DELETE CASCADE;


--
-- Name: primary_goal_snapshots primary_goal_snapshots_corpus_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.primary_goal_snapshots
    ADD CONSTRAINT primary_goal_snapshots_corpus_fkey FOREIGN KEY (owner_id, corpus_id) REFERENCES public.corpora(owner_id, id) ON DELETE CASCADE;


--
-- Name: primary_goal_snapshots primary_goal_snapshots_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.primary_goal_snapshots
    ADD CONSTRAINT primary_goal_snapshots_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: primary_goal_snapshots primary_goal_snapshots_source_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.primary_goal_snapshots
    ADD CONSTRAINT primary_goal_snapshots_source_fkey FOREIGN KEY (owner_id, source_material_id) REFERENCES public.source_materials(owner_id, id) ON DELETE CASCADE;


--
ALTER TABLE public.reading_history
    ADD CONSTRAINT reading_history_goal_snapshot_fkey
        FOREIGN KEY (owner_id, goal_snapshot_id)
        REFERENCES public.primary_goal_snapshots(owner_id, id)
        NOT VALID;

ALTER TABLE public.primary_goals
    ADD COLUMN snapshot_id uuid;
ALTER TABLE public.primary_goals
    ADD CONSTRAINT primary_goals_snapshot_fkey FOREIGN KEY (owner_id, snapshot_id) REFERENCES public.primary_goal_snapshots(owner_id, id);

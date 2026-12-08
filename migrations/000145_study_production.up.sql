-- Study production progress and its review log (ADR 0166 decision 8, spec
-- #3505, ticket #3506). Production practice gives a Mature word a second FSRS
-- memory, the one a Production card grades. It never touches Study progress,
-- the review log, maturity, coverage or the evidence page, so nothing that
-- reads those reads these tables.
--
-- study_production_progress is one row per word: the FSRS state a Production
-- card grades. It uniquely references the word's Study progress and is deleted
-- with it. It is words only: an Idiom gets no Production card, so no row is
-- written for one.
--
-- study_production_review_log is append-only, enforced as study_review_log is:
-- one row per production grade, enough to replay a word's production history
-- under other FSRS parameters. Each row names the sentence used as the review
-- log names it: the word's Study material (always set), the context kind and,
-- for a Review-context row, the Review context, under the review log's check.
-- The least recently used sentence is worked out from this log.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: two new tables and their indexes; no existing table or row changes.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. To tell an unapplied 144 from a
-- failed one, read schema_migrations: version 143 with dirty = false means 144
-- never ran, so restart; version 144 with dirty = true means the failed run
-- applied nothing, so fix the reported cause, `migrate force 143` (the
-- migration before 144), and restart so the migration runs 144 again. See
-- doc/operations.md ("Start the rest of the stack").
--
-- Failure detection: a malformed statement makes the migration abort; a
-- wrong-but-valid shape surfaces at startup as a production query error, and
-- the append-only trigger raises if a production log row is ever rewritten.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration drops both tables and the trigger function; it is a
-- development convenience, not a supported production rollback.
CREATE TABLE public.study_production_progress (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    progress_id uuid NOT NULL,
    state text DEFAULT 'new'::text NOT NULL,
    due timestamptz NOT NULL,
    stability double precision DEFAULT 0 NOT NULL,
    difficulty double precision DEFAULT 0 NOT NULL,
    scheduled_days bigint DEFAULT 0 NOT NULL,
    reps bigint DEFAULT 0 NOT NULL,
    lapses bigint DEFAULT 0 NOT NULL,
    remaining_steps integer DEFAULT 0 NOT NULL,
    last_review timestamptz,
    created_at timestamptz DEFAULT now() NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT study_production_progress_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_production_progress_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_production_progress_study_fkey FOREIGN KEY (owner_id, progress_id) REFERENCES public.study_progress(owner_id, id) ON DELETE CASCADE,
    CONSTRAINT study_production_progress_state_check CHECK ((state = ANY (ARRAY['new'::text, 'learning'::text, 'review'::text, 'relearning'::text]))),
    CONSTRAINT study_production_progress_counts_check CHECK ((scheduled_days >= 0 AND reps >= 0 AND lapses >= 0 AND remaining_steps >= 0))
);

-- A word has at most one Production progress, always its own.
CREATE UNIQUE INDEX study_production_progress_word_idx
    ON public.study_production_progress(owner_id, progress_id);

-- Append-only: one row per graded production review.
CREATE TABLE public.study_production_review_log (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    production_id uuid NOT NULL,
    material_id uuid NOT NULL,
    grade text NOT NULL,
    reviewed_at timestamptz NOT NULL,
    study_day date NOT NULL,
    state_before jsonb NOT NULL,
    state_after jsonb NOT NULL,
    context_kind text NOT NULL,
    review_context_id uuid,
    created_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT study_production_review_log_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_production_review_log_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_production_review_log_production_fkey FOREIGN KEY (owner_id, production_id) REFERENCES public.study_production_progress(owner_id, id) ON DELETE CASCADE,
    CONSTRAINT study_production_review_log_material_fkey FOREIGN KEY (owner_id, material_id) REFERENCES public.study_material(owner_id, id),
    CONSTRAINT study_production_review_log_context_fkey FOREIGN KEY (owner_id, review_context_id) REFERENCES public.study_review_context(owner_id, id),
    CONSTRAINT study_production_review_log_grade_check CHECK ((grade = ANY (ARRAY['again'::text, 'got-it'::text]))),
    CONSTRAINT study_production_review_log_state_check CHECK ((jsonb_typeof(state_before) = 'object'::text AND jsonb_typeof(state_after) = 'object'::text)),
    CONSTRAINT study_production_review_log_context_kind_check CHECK ((context_kind = ANY (ARRAY['introducing'::text, 'review-context'::text]))),
    CONSTRAINT study_production_review_log_context_check CHECK (((context_kind = 'review-context'::text AND review_context_id IS NOT NULL) OR (context_kind IS DISTINCT FROM 'review-context'::text AND review_context_id IS NULL)))
);

CREATE INDEX study_production_review_log_production_idx
    ON public.study_production_review_log(owner_id, production_id, reviewed_at);

-- A logged production review is never rewritten. Rows leave with their owner
-- and with the Production progress a Study progress deletion cascades, so the
-- guard covers updates.
CREATE FUNCTION public.study_production_review_log_append_only() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    RAISE EXCEPTION 'study_production_review_log is append-only';
END;
$$;

CREATE TRIGGER study_production_review_log_append_only
    BEFORE UPDATE ON public.study_production_review_log
    FOR EACH ROW EXECUTE FUNCTION public.study_production_review_log_append_only();

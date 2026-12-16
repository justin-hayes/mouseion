-- A learner's daily Study plan (ADR 0193 §2, §3, §5, §11; spec #4093, ticket
-- #4101). Each language Study serves has one plan per Study day holding the
-- day's cards: their kind, position and Study-item identity. A plan owns its
-- language; its entries inherit it.
--
-- The row is unique per learner, normalized language and Study day. answer_count
-- is the running count of answers given in the session; started_at is when
-- Today first served a card from the plan or first showed its finished state
-- (additive to §11, needed by §4/§6's "entries already shown" and top-up rules).
-- An entry's completed_at is set in the same transaction as a Got it (or Already
-- known for a new word); an entry answered Again stays incomplete. removed_at
-- with removed_reason records an entry leaving the plan (§7). shown_at is when
-- the server first served that entry as the session's current card (additive to
-- §11; not on Show answer or grading); returns_after is reserved for §4's Again
-- gap. All four additive lifecycle columns are NULL until set. Plans are kept as
-- history and never pruned.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: two new tables with their constraints and indexes; no existing table,
-- column or row changes, and no backfill: no learner has a daily plan before
-- these tables exist.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. To tell an unapplied 158 from a
-- failed 158, read schema_migrations: version 157 with dirty = false means 158
-- never ran, so restart; version 158 with dirty = true means the failed run
-- applied nothing, so fix the reported cause, `migrate force 157` (the
-- migration before 158), and restart so the migration runs 158 again. See
-- doc/operations.md ("Start the rest of the stack").
--
-- Failure detection: a malformed statement makes the migration abort; a
-- wrong-but-valid shape surfaces when Study reads or writes a daily plan as a
-- query error, and the check constraints reject out-of-shape rows.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration drops both tables; it is a development convenience, not a
-- supported production rollback, and loses every learner's daily plans.
CREATE TABLE public.study_day_plan (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    language text NOT NULL,
    study_day date NOT NULL,
    no_new_words_today boolean DEFAULT false NOT NULL,
    answer_count integer DEFAULT 0 NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    started_at timestamptz NULL,
    CONSTRAINT study_day_plan_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_day_plan_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_day_plan_language_check CHECK (btrim(language) <> ''::text),
    CONSTRAINT study_day_plan_answer_count_check CHECK (answer_count >= 0)
);

-- A learner has one plan per language and Study day.
CREATE UNIQUE INDEX study_day_plan_day_idx
    ON public.study_day_plan(owner_id, language, study_day);

CREATE TABLE public.study_day_plan_item (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    plan_id uuid NOT NULL,
    position bigint NOT NULL,
    kind text NOT NULL,
    item_kind text DEFAULT 'word'::text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    shown_at timestamptz NULL,
    completed_at timestamptz NULL,
    removed_at timestamptz NULL,
    removed_reason text NULL,
    returns_after integer NULL,
    CONSTRAINT study_day_plan_item_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_day_plan_item_plan_fkey FOREIGN KEY (owner_id, plan_id)
        REFERENCES public.study_day_plan(owner_id, id) ON DELETE CASCADE,
    CONSTRAINT study_day_plan_item_position_unique UNIQUE (owner_id, plan_id, position) DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT study_day_plan_item_position_check CHECK (position >= 0),
    CONSTRAINT study_day_plan_item_kind_check CHECK (kind = ANY (ARRAY['review'::text, 'new-word'::text, 'production-review'::text, 'first-production'::text])),
    CONSTRAINT study_day_plan_item_item_kind_check CHECK (item_kind = ANY (ARRAY['word'::text, 'idiom'::text])),
    CONSTRAINT study_day_plan_item_removed_reason_check CHECK (removed_reason IS NULL OR removed_reason = ANY (ARRAY['discarded'::text, 'held'::text, 'withdrawn'::text, 'reintroduced'::text, 'ineligible'::text, 'setting'::text, 'status'::text])),
    CONSTRAINT study_day_plan_item_returns_after_check CHECK (returns_after >= 0),
    CONSTRAINT study_day_plan_item_removed_check CHECK ((removed_at IS NULL) = (removed_reason IS NULL)),
    CONSTRAINT study_day_plan_item_identity_check CHECK (
        btrim(canonical_lemma) <> ''::text AND (
            (item_kind = 'idiom'::text AND upos = ''::text AND lexical_discriminator = ''::text)
            OR (item_kind = 'word'::text AND btrim(upos) <> ''::text)
        )
    )
);

-- A word has at most one entry of each kind in a plan.
CREATE UNIQUE INDEX study_day_plan_item_identity_idx
    ON public.study_day_plan_item(owner_id, plan_id, kind, item_kind, canonical_lemma, upos, lexical_discriminator);

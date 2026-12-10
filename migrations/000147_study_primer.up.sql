-- Primer batches and their cards (ADR 0178 decision 7, spec #3646, ticket
-- #3649). Priming prepares the learner for reading and claims nothing: it
-- creates no Study progress, review-log row, forecast or coverage change, so
-- nothing that reads those reads these tables.
--
-- study_primer_batch is one row per offered Primer batch: the learner's
-- language and Study day, the outcome (offered, taken or declined), and when it
-- was offered and answered. answered_at is set exactly when the outcome is
-- taken or declined. The day's cap counts its taken and declined rows, as the
-- New-word ledger counts its batches.
--
-- study_primer_card is one row per word of a taken batch: the word's identity as
-- Study progress keys it (words only), the Study material the card shows, its
-- position in the batch, and its first answer with its time and when Got it
-- completed it. A word is retired from priming when any of its cards was first
-- answered Got it (ADR 0178 §5). Later Again answers within a batch are not
-- stored: they only reorder the batch.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: two new tables and their indexes; no existing table, column or row
-- changes.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. To tell an unapplied 146 from a
-- failed 147, read schema_migrations: version 146 with dirty = false means 147
-- never ran, so restart; version 147 with dirty = true means the failed run
-- applied nothing, so fix the reported cause, `migrate force 146` (the
-- migration before 147), and restart so the migration runs 147 again. See
-- doc/operations.md ("Start the rest of the stack").
--
-- Failure detection: a malformed statement makes the migration abort; a
-- wrong-but-valid shape surfaces at startup as a Primer query error, and an
-- out-of-shape batch or card row raises its table's check constraint.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration drops both tables; it is a development convenience, not a
-- supported production rollback.
CREATE TABLE public.study_primer_batch (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    language text NOT NULL,
    study_day date NOT NULL,
    outcome text DEFAULT 'offered'::text NOT NULL,
    offered_at timestamptz NOT NULL,
    answered_at timestamptz,
    created_at timestamptz DEFAULT now() NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT study_primer_batch_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_primer_batch_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_primer_batch_language_check CHECK ((btrim(language) <> ''::text)),
    CONSTRAINT study_primer_batch_outcome_check CHECK ((outcome = ANY (ARRAY['offered'::text, 'taken'::text, 'declined'::text]))),
    CONSTRAINT study_primer_batch_answered_check CHECK (((outcome = 'offered'::text) = (answered_at IS NULL)))
);

-- The day's ledger and the open offer are read by owner, language and day.
CREATE INDEX study_primer_batch_day_idx
    ON public.study_primer_batch(owner_id, language, study_day);

CREATE TABLE public.study_primer_card (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    batch_id uuid NOT NULL,
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    material_id uuid NOT NULL,
    "position" integer NOT NULL,
    first_answer text,
    first_answered_at timestamptz,
    got_it_at timestamptz,
    created_at timestamptz DEFAULT now() NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT study_primer_card_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_primer_card_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_primer_card_batch_fkey FOREIGN KEY (owner_id, batch_id) REFERENCES public.study_primer_batch(owner_id, id) ON DELETE CASCADE,
    CONSTRAINT study_primer_card_material_fkey FOREIGN KEY (owner_id, material_id) REFERENCES public.study_material(owner_id, id),
    CONSTRAINT study_primer_card_identity_check CHECK ((btrim(language) <> ''::text AND btrim(canonical_lemma) <> ''::text AND btrim(upos) <> ''::text)),
    CONSTRAINT study_primer_card_position_check CHECK (("position" >= 0)),
    CONSTRAINT study_primer_card_first_answer_check CHECK ((first_answer IS NULL OR first_answer = ANY (ARRAY['again'::text, 'got-it'::text]))),
    CONSTRAINT study_primer_card_answered_check CHECK (((first_answer IS NULL) = (first_answered_at IS NULL))),
    CONSTRAINT study_primer_card_got_it_check CHECK (((first_answer IS DISTINCT FROM 'got-it'::text) OR got_it_at IS NOT NULL) AND (got_it_at IS NULL OR first_answered_at IS NOT NULL))
);

-- A word is in a batch at most once, and a batch holds one card per position.
CREATE UNIQUE INDEX study_primer_card_identity_idx
    ON public.study_primer_card(owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator);

CREATE UNIQUE INDEX study_primer_card_position_idx
    ON public.study_primer_card(owner_id, batch_id, "position");

-- The day's cards are read with their batches by owner, language and day.
CREATE INDEX study_primer_card_batch_idx
    ON public.study_primer_card(owner_id, batch_id, "position");

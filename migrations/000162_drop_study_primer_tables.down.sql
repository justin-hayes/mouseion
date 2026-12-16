-- Development convenience only (ADR 0038, ADR 0070). This recreates
-- public.study_primer_batch and public.study_primer_card empty in their shape
-- as of migration 000161 (combining 000147 and alterations 000151, 000152,
-- 000154, 000155 and 000156). Their rows are not restored: both tables are
-- empty. The deleted study_prepare_primer_material River jobs are not restored
-- either; the job cleanup's down is the SELECT 1 below. public.study_screening_not_yet
-- and public.study_already_known_event are not touched.
--
-- Forward-only in production. A production rollback restores the pre-migration
-- backup instead, never relies on this down migration.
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
    span integer,
    CONSTRAINT study_primer_batch_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_primer_batch_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_primer_batch_language_check CHECK ((btrim(language) <> ''::text)),
    CONSTRAINT study_primer_batch_outcome_check CHECK ((outcome = ANY (ARRAY['offered'::text, 'taken'::text, 'declined'::text]))),
    CONSTRAINT study_primer_batch_answered_check CHECK (((outcome = 'offered'::text) = (answered_at IS NULL)))
);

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
    material_id uuid,
    "position" integer NOT NULL,
    first_answer text,
    first_answered_at timestamptz,
    got_it_at timestamptz,
    created_at timestamptz DEFAULT now() NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    revealed_at timestamptz,
    checked_at timestamptz,
    CONSTRAINT study_primer_card_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_primer_card_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_primer_card_batch_fkey FOREIGN KEY (owner_id, batch_id) REFERENCES public.study_primer_batch(owner_id, id) ON DELETE CASCADE,
    CONSTRAINT study_primer_card_material_fkey FOREIGN KEY (owner_id, material_id) REFERENCES public.study_material(owner_id, id),
    CONSTRAINT study_primer_card_identity_check CHECK ((btrim(language) <> ''::text AND btrim(canonical_lemma) <> ''::text AND btrim(upos) <> ''::text)),
    CONSTRAINT study_primer_card_position_check CHECK (("position" >= 0)),
    CONSTRAINT study_primer_card_first_answer_check CHECK ((first_answer IS NULL OR first_answer = ANY (ARRAY['again'::text, 'got-it'::text, 'already-known'::text]))),
    CONSTRAINT study_primer_card_answered_check CHECK (((first_answer IS NULL) = (first_answered_at IS NULL))),
    CONSTRAINT study_primer_card_got_it_check CHECK (((first_answer IS DISTINCT FROM 'got-it'::text) OR got_it_at IS NOT NULL) AND (got_it_at IS NULL OR first_answered_at IS NOT NULL))
);

CREATE UNIQUE INDEX study_primer_card_identity_idx
    ON public.study_primer_card(owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator);

CREATE UNIQUE INDEX study_primer_card_position_idx
    ON public.study_primer_card(owner_id, batch_id, "position");

-- The job cleanup is data-only discard; the deleted rows are not restored.
SELECT 1;

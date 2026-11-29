-- Study status per study language (ADR 0145, spec #2958). A study language is
-- Acquiring, Maintaining or Paused; the learner chooses it on the Study
-- overview. A language with no row is Acquiring, so there is no backfill and no
-- row is written until the learner chooses.
--
-- The set of study languages stays derived from Books and Study progress (ADR
-- 0043): a row here never adds a language, and there is no foreign key to Books,
-- so the status survives the language leaving the derived set and is there when
-- it returns. Language is the canonical base form (ADR 0046).
--
-- Additive structural DDL only: one new table. Forward-only in production
-- (ADR 0038, ADR 0070).
CREATE TABLE public.study_language_setting (
    owner_id uuid NOT NULL,
    language text NOT NULL,
    status text NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT study_language_setting_pkey PRIMARY KEY (owner_id, language),
    CONSTRAINT study_language_setting_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_language_setting_language_check CHECK ((btrim(language) <> ''::text)),
    CONSTRAINT study_language_setting_status_check CHECK ((status = ANY (ARRAY['acquiring'::text, 'maintaining'::text, 'paused'::text])))
);

-- A learner's Production choice for one word (ADR 0192 §3, §4, §5; spec #4092,
-- ticket #4097). Practise producing records include and Don't practise
-- producing records exclude; the latest choice for a word wins. A choice
-- changes no Study progress, review log, coverage, evidence or Production
-- progress: include makes a Mature word practise production whatever its
-- language frequency, exclude stops it practising production, and a word that
-- keeps Production progress resumes it when included again.
--
-- The row is keyed by the word's vocabulary identity exactly as Study progress
-- keys it: language, canonical_lemma, upos and lexical_discriminator, owned by
-- the learner. It is words only: an Idiom gets no Production card and no
-- choice. chosen_at is when the learner chose, on the application's clock;
-- created_at is when the row was inserted and updated_at is the row's version,
-- advanced strictly on every effective change so an undo receipt cannot match
-- a later choice.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one new table and its unique identity index; no existing table,
-- column or row changes, and no backfill: no learner has made a Production
-- choice before this table exists.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. To tell an unapplied 155 from a
-- failed 155, read schema_migrations: version 154 with dirty = false means 155
-- never ran, so restart; version 155 with dirty = true means the failed run
-- applied nothing, so fix the reported cause, `migrate force 154` (the
-- migration before 155), and restart so the migration runs 155 again. See
-- doc/operations.md ("Start the rest of the stack").
--
-- Failure detection: a malformed statement makes the migration abort; a
-- wrong-but-valid shape surfaces when Study first reads or writes Production
-- choices as a query error, and the check constraints reject out-of-shape rows.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration drops the table; it is a development convenience, not a
-- supported production rollback, and loses every learner's Production choices.
CREATE TABLE public.study_production_choice (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    choice text NOT NULL,
    chosen_at timestamptz NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT study_production_choice_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_production_choice_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_production_choice_identity_check CHECK ((btrim(language) <> ''::text AND btrim(canonical_lemma) <> ''::text AND btrim(upos) <> ''::text)),
    CONSTRAINT study_production_choice_choice_check CHECK ((choice = ANY (ARRAY['include'::text, 'exclude'::text])))
);

-- A word has at most one Production choice per learner.
CREATE UNIQUE INDEX study_production_choice_identity_idx
    ON public.study_production_choice(owner_id, language, canonical_lemma, upos, lexical_discriminator);

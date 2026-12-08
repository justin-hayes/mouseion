-- Study lemma mismatches (issue #2723). When Study material preparation asks the
-- provider for a word's contextual Gloss and the provider answers
-- lemma_mismatch (the sentence uses a different lexeme), preparation moves on
-- to the word's next sentence. This records the answer, so the sentence is
-- never sent to the provider again for the same word while the same Analysis
-- run is current: not on a River retry, a later attempt after the evidence
-- changed, a re-introduction or a refresh pinned to it.
--
-- One row per word and occurrence the provider rejected. The word is the full
-- vocabulary identity, the same columns as study_material; Idioms are not
-- recorded. The occurrence (Book, analysis run, corpus, sentence and token) is
-- the one the request named. Preparation matches a row by its run and sentence,
-- as it matches a retired context, so every occurrence of the word in that
-- sentence is skipped. A row is not carried across an Analysis update: a new
-- run is new evidence and may give the sentence another lemma. The row is
-- evidence for preparation only. It is never shown to the learner, flags no
-- occurrence and changes no vocabulary identity (ADR 0136).
--
-- book_id and corpus_id are plain data. analysis_run_id cascades, so a deleted
-- run takes its rows with it.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one new, empty table and its constraints; no existing row is read or
-- rewritten, and there is no backfill.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. Fix the reported cause and
-- `migrate force 143` (the migration before 144), then migrate up again.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration is a development convenience, not a supported production
-- rollback; it drops the table, so a rejected sentence may be sent to the
-- provider once more.
CREATE TABLE public.study_lemma_mismatch (
    owner_id uuid NOT NULL,
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    book_id uuid NOT NULL,
    analysis_run_id uuid NOT NULL,
    corpus_id uuid NOT NULL,
    sentence_ordinal bigint NOT NULL,
    token_ordinal bigint NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT study_lemma_mismatch_pkey PRIMARY KEY (owner_id, language, canonical_lemma, upos, lexical_discriminator, analysis_run_id, sentence_ordinal, token_ordinal),
    CONSTRAINT study_lemma_mismatch_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_lemma_mismatch_run_fkey FOREIGN KEY (analysis_run_id) REFERENCES public.analysis_runs(id) ON DELETE CASCADE,
    CONSTRAINT study_lemma_mismatch_identity_check CHECK ((btrim(language) <> ''::text AND btrim(canonical_lemma) <> ''::text AND btrim(upos) <> ''::text))
);

-- The run's cascade looks rows up by run.
CREATE INDEX study_lemma_mismatch_run_idx
    ON public.study_lemma_mismatch(analysis_run_id);

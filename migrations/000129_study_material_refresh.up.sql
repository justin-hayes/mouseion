-- Study material refresh (ADR 0154, spec #3218, ticket #3220). When an Analysis
-- update changes the sentence holding a word's introducing token, a word in
-- study keeps its current card until a replacement is prepared from the same
-- occurrence in the new sentence. The replacement is a pending Study material
-- record that points at the material it refreshes: the earlier card stays
-- current throughout, and no word is ever left without one.
--
-- refresh_of_id is that reference. It is null on every ordinary record and on a
-- completed replacement: completion clears it, so the refresh then simply is
-- the word's current material and a later Analysis update can refresh it again.
-- It is a self-reference to the same learner's material. Additive and nullable
-- with no backfill; no existing row is rewritten.
--
-- A non-ready record may carry the pinned source occurrence exactly when it is
-- a refresh; every other pending or unpreparable record still carries none. The
-- one-current-material-per-item index ignores in-flight refreshes, so a word can
-- hold its earlier material and its replacement at once. At most one replacement
-- is in flight per material.
--
-- The one-record-per-word-and-evidence rule also ignores an in-flight refresh:
-- the word's page-time correction check relocates the earlier material to the
-- new run, so the earlier material and its ready replacement can name the same
-- evidence while both exist. Completion supersedes the earlier material before
-- the replacement's reference is cleared, so the rule then sees one row.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one nullable column and additive constraints; the two indexes are
-- rebuilt, which reads the table without rewriting it.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. Fix the reported cause and
-- `migrate force 128` (the migration before 129), then migrate up again.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration is a development convenience, not a supported production
-- rollback; it restores the earlier constraint and index and drops the column.
ALTER TABLE public.study_material
    ADD COLUMN refresh_of_id uuid,
    ADD CONSTRAINT study_material_refresh_fkey FOREIGN KEY (owner_id, refresh_of_id)
        REFERENCES public.study_material(owner_id, id),
    ADD CONSTRAINT study_material_refresh_check CHECK (refresh_of_id IS NULL OR refresh_of_id <> id);

ALTER TABLE public.study_material
    DROP CONSTRAINT study_material_pending_check,
    ADD CONSTRAINT study_material_pending_check CHECK (
        state = 'ready'::text
        OR (refresh_of_id IS NOT NULL AND book_id IS NOT NULL AND analysis_run_id IS NOT NULL
            AND corpus_id IS NOT NULL AND sentence_ordinal IS NOT NULL AND token_ordinal IS NOT NULL)
        OR (refresh_of_id IS NULL AND book_id IS NULL AND analysis_run_id IS NULL
            AND corpus_id IS NULL AND sentence_ordinal IS NULL AND token_ordinal IS NULL)
    );

DROP INDEX public.study_material_current_word_idx;
CREATE UNIQUE INDEX study_material_current_word_idx
    ON public.study_material(owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator)
    WHERE superseded_at IS NULL AND refresh_of_id IS NULL;

DROP INDEX public.study_material_word_evidence_idx;
CREATE UNIQUE INDEX study_material_word_evidence_idx
    ON public.study_material(owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, analysis_run_id, sentence_ordinal, token_ordinal)
    WHERE state = 'ready' AND superseded_at IS NULL AND refresh_of_id IS NULL;

CREATE UNIQUE INDEX study_material_refresh_of_idx
    ON public.study_material(owner_id, refresh_of_id)
    WHERE refresh_of_id IS NOT NULL;

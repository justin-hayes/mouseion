-- Development convenience only; not a supported production rollback (ADR 0038,
-- ADR 0070). In-flight refresh records cannot exist under the earlier schema:
-- the pending-record constraint allows no source on a non-ready record, and the
-- one-current-material index would count the earlier material and its
-- replacement. Delete them first, so the earlier constraints can be restored.
-- The earlier material each one replaced is left current.
DELETE FROM public.study_material WHERE refresh_of_id IS NOT NULL;

DROP INDEX public.study_material_refresh_of_idx;
DROP INDEX public.study_material_current_word_idx;
CREATE UNIQUE INDEX study_material_current_word_idx
    ON public.study_material(owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator)
    WHERE superseded_at IS NULL;

DROP INDEX public.study_material_word_evidence_idx;
CREATE UNIQUE INDEX study_material_word_evidence_idx
    ON public.study_material(owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, analysis_run_id, sentence_ordinal, token_ordinal)
    WHERE state = 'ready' AND superseded_at IS NULL;

ALTER TABLE public.study_material
    DROP CONSTRAINT study_material_pending_check,
    ADD CONSTRAINT study_material_pending_check CHECK (
        state = 'ready'::text
        OR (book_id IS NULL AND analysis_run_id IS NULL AND corpus_id IS NULL
            AND sentence_ordinal IS NULL AND token_ordinal IS NULL)
    );

ALTER TABLE public.study_material
    DROP CONSTRAINT study_material_refresh_check,
    DROP CONSTRAINT study_material_refresh_fkey,
    DROP COLUMN refresh_of_id;

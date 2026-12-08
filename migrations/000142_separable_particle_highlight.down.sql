-- Down migrations are a development convenience, not a supported production rollback (ADR 0038, ADR 0070).
ALTER TABLE public.study_review_context
    DROP COLUMN matched_token_ordinals;

UPDATE public.study_material SET matched_token_ordinals = '{}' WHERE item_kind = 'word';

ALTER TABLE public.study_material
    DROP CONSTRAINT study_material_matched_tokens_check,
    ADD CONSTRAINT study_material_matched_tokens_check CHECK ((
        (item_kind = 'word' AND cardinality(matched_token_ordinals) = 0)
        OR (item_kind = 'idiom' AND (state <> 'ready' OR cardinality(matched_token_ordinals) > 0))
    ));

COMMENT ON COLUMN public.study_material.matched_token_ordinals IS 'Idiom material: the sentence token ordinals the headword matched, in sentence order; empty for a word';

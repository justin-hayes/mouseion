-- Study highlights a separable verb's particle (ADR 0067 decision 3, issue
-- #2722). The particle positions are decided at preparation time and stored,
-- so no page request reads the dependency parse or calls a provider (#2711).
--
-- Stored shape: matched_token_ordinals, which already holds an Idiom's matched
-- words, may now also hold a word's. A word's are its observed verb token plus
-- each compound:prt particle whose head is that verb token, in sentence order.
-- A word with no separable particle keeps the empty array, so every other word
-- is unchanged. study_review_context gets the same column, with the same
-- meaning; its rows are always words.
--
-- STRUCTURAL only (ADR 0038): study_material's CHECK stops requiring an empty
-- array for a word, and study_review_context gains one column with a constant
-- default, which Postgres fills without a rewrite. No data backfill: material
-- and contexts prepared before this change keep an empty array and render the
-- verb-only highlight until they are next prepared.
--
-- Compatibility boundary: an old binary reads a word's array and ignores it
-- (it marks matched words only for an Idiom), and writes the empty array. Old
-- and new binaries therefore see the same rows. Forward-only in production
-- (ADR 0038, ADR 0070).
--
-- Ownership: the release operator, through the normal startup migration pass.
-- Expected impact: one constraint swap on study_material, which re-checks its
-- rows under a brief lock, and one ADD COLUMN; no rows are rewritten.
ALTER TABLE public.study_material
    DROP CONSTRAINT study_material_matched_tokens_check,
    ADD CONSTRAINT study_material_matched_tokens_check CHECK ((
        item_kind = 'word'
        OR (item_kind = 'idiom' AND (state <> 'ready' OR cardinality(matched_token_ordinals) > 0))
    ));

COMMENT ON COLUMN public.study_material.matched_token_ordinals IS 'The sentence token ordinals the card marks, in sentence order: an Idiom''s matched words, or a separable verb''s verb token and particles; empty for any other word';

ALTER TABLE public.study_review_context
    ADD COLUMN matched_token_ordinals integer[] DEFAULT '{}'::integer[] NOT NULL;

COMMENT ON COLUMN public.study_review_context.matched_token_ordinals IS 'A separable verb''s verb token and particle ordinals in the sentence, in sentence order; empty for any other word';

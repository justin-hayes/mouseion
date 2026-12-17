-- Development convenience only (ADR 0038, ADR 0070). This recreates
-- public.study_screening_not_yet empty at the shape migration 000150 left it
-- (its columns, primary key, owner foreign key, item_kind and identity checks
-- and language index). The Not-yet answers are not restored.
--
-- Forward-only in production. A production rollback restores the pre-migration
-- backup instead, never relies on this down migration.
CREATE TABLE public.study_screening_not_yet (
    owner_id uuid NOT NULL,
    item_kind text DEFAULT 'word'::text NOT NULL,
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    answered_at timestamptz NOT NULL,
    CONSTRAINT study_screening_not_yet_pkey PRIMARY KEY (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator),
    CONSTRAINT study_screening_not_yet_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_screening_not_yet_item_kind_check CHECK ((item_kind = ANY (ARRAY['word'::text, 'idiom'::text]))),
    CONSTRAINT study_screening_not_yet_identity_check CHECK ((btrim(language) <> ''::text AND btrim(canonical_lemma) <> ''::text AND ((item_kind = 'word'::text AND btrim(upos) <> ''::text) OR (item_kind = 'idiom'::text AND upos = ''::text AND lexical_discriminator = ''::text))))
);

CREATE INDEX study_screening_not_yet_language_idx
    ON public.study_screening_not_yet(owner_id, language);

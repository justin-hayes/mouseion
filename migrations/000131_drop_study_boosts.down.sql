-- Recreate the retired tables at the shape migration 000087 left them. Data is
-- not restored; down is not a destructive production rollback path (AGENTS.md,
-- ADR 0038, ADR 0070).
CREATE TABLE public.study_boost (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    language text NOT NULL,
    book_id uuid NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    ended_at timestamptz,
    end_reason text,
    CONSTRAINT study_boost_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_boost_language_key UNIQUE (owner_id, id, language),
    CONSTRAINT study_boost_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_boost_book_fkey FOREIGN KEY (owner_id, book_id) REFERENCES public.books(owner_id, id) ON DELETE CASCADE,
    CONSTRAINT study_boost_language_check CHECK ((btrim(language) <> ''::text)),
    CONSTRAINT study_boost_end_reason_check CHECK ((end_reason IS NULL OR end_reason = ANY (ARRAY['removed'::text, 'book_removed'::text]))),
    CONSTRAINT study_boost_end_pairing_check CHECK (((ended_at IS NULL) = (end_reason IS NULL)))
);

CREATE INDEX study_boost_active_idx
    ON public.study_boost(owner_id, language, created_at DESC, id DESC)
    WHERE ended_at IS NULL;
CREATE INDEX study_boost_book_idx
    ON public.study_boost(owner_id, book_id);

CREATE TABLE public.study_boost_item (
    owner_id uuid NOT NULL,
    boost_id uuid NOT NULL,
    rank integer NOT NULL,
    item_kind text DEFAULT 'word'::text NOT NULL,
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    CONSTRAINT study_boost_item_pkey PRIMARY KEY (owner_id, boost_id, rank),
    CONSTRAINT study_boost_item_boost_fkey FOREIGN KEY (owner_id, boost_id, language) REFERENCES public.study_boost(owner_id, id, language) ON DELETE CASCADE,
    CONSTRAINT study_boost_item_rank_check CHECK ((rank > 0)),
    CONSTRAINT study_boost_item_item_kind_check CHECK ((item_kind = ANY (ARRAY['word'::text, 'idiom'::text]))),
    CONSTRAINT study_boost_item_identity_check CHECK ((btrim(language) <> ''::text AND btrim(canonical_lemma) <> ''::text AND ((item_kind = 'word'::text AND btrim(upos) <> ''::text) OR (item_kind = 'idiom'::text AND upos = ''::text AND lexical_discriminator = ''::text))))
);

CREATE UNIQUE INDEX study_boost_item_identity_idx
    ON public.study_boost_item(owner_id, boost_id, item_kind, canonical_lemma, upos, lexical_discriminator);
CREATE INDEX study_boost_item_lookup_idx
    ON public.study_boost_item(owner_id, language, item_kind, canonical_lemma, upos, lexical_discriminator);

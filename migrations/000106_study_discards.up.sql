-- Study discards (ADR 0146, spec #3000, ticket #3001). A learner discards a
-- Study item (a word, later an Idiom) they never want Study to offer, from the
-- card that introduces it. A discard is a learner answer on the item and
-- claims no knowledge: it never makes the item Mature (ADR 0136 §5).
--
-- Owned by learner and study language, and keyed by the item's identity like
-- Study progress: item_kind, language, canonical_lemma, upos and
-- lexical_discriminator. An Idiom keeps its headword in canonical_lemma and
-- leaves upos and lexical_discriminator empty. There is at most one discard of
-- an identity per learner; restoring the item deletes the row. The row is plain
-- identity data, not a reference to study_progress: progress can be removed
-- (Discard of a never-graded word removes it), and reports already key by
-- identity the same way.
--
-- discarded_at is when the learner discarded the item, on the application's
-- clock. recorded_at is the database clock at insert; Undo of a discard
-- compares it with the times the database stamps on later Study actions, as
-- Study reports do (migration 000073).
--
-- progress_material_id and progress_introduced_at are what Undo puts back when
-- the discard removed the item's never-graded Study progress: the material the
-- word was introduced with and when it was introduced. They are null when the
-- discard removed no progress (a word with graded reviews keeps its progress,
-- and held words keep it, so Restore resumes it).
--
-- Additive and forward-only (ADR 0038, ADR 0070); no backfill: no item has been
-- discarded before this table exists. The down migration is a development
-- convenience, not a supported production rollback.
CREATE TABLE public.study_discard (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    item_kind text DEFAULT 'word'::text NOT NULL,
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    progress_material_id uuid,
    progress_introduced_at timestamptz,
    discarded_at timestamptz NOT NULL,
    recorded_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT study_discard_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_discard_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_discard_material_fkey FOREIGN KEY (owner_id, progress_material_id, item_kind) REFERENCES public.study_material(owner_id, id, item_kind),
    CONSTRAINT study_discard_item_kind_check CHECK ((item_kind = ANY (ARRAY['word'::text, 'idiom'::text]))),
    CONSTRAINT study_discard_identity_check CHECK ((btrim(language) <> ''::text AND btrim(canonical_lemma) <> ''::text AND ((item_kind = 'word'::text AND btrim(upos) <> ''::text) OR (item_kind = 'idiom'::text AND upos = ''::text AND lexical_discriminator = ''::text)))),
    CONSTRAINT study_discard_progress_check CHECK (((progress_material_id IS NULL) = (progress_introduced_at IS NULL)))
);

-- One discard per identity per learner.
CREATE UNIQUE INDEX study_discard_identity_idx
    ON public.study_discard(owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator);

-- A learner's discards in a study language, oldest first.
CREATE INDEX study_discard_language_idx
    ON public.study_discard(owner_id, language, discarded_at);

-- The discard that removed a never-graded word's progress, found by the
-- material the card showed.
CREATE INDEX study_discard_material_idx
    ON public.study_discard(owner_id, progress_material_id)
    WHERE progress_material_id IS NOT NULL;

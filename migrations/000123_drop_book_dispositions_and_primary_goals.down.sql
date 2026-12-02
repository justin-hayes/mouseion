-- Recreate the retired tables at the shape migration 000122 left: the
-- disposition with its revision and the retired Set Aside value refused, and
-- the Current reading role without its snapshot. Data is not restored; down is
-- not a destructive production rollback path (AGENTS.md).
CREATE TABLE public.book_dispositions (
    owner_id uuid NOT NULL,
    book_id uuid NOT NULL,
    disposition text NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    revision bigint NOT NULL DEFAULT 1,
    CONSTRAINT book_dispositions_pkey PRIMARY KEY (owner_id, book_id),
    CONSTRAINT book_dispositions_owner_book_fkey FOREIGN KEY (owner_id, book_id) REFERENCES public.books(owner_id, id) ON DELETE CASCADE,
    CONSTRAINT book_dispositions_disposition_check CHECK (disposition = ANY (ARRAY['inbox'::text, 'to_read'::text]))
);

CREATE TABLE public.primary_goals (
    owner_id uuid NOT NULL,
    book_id uuid NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    language text NOT NULL,
    CONSTRAINT primary_goals_language_nonempty CHECK ((btrim(language) <> ''::text))
);

ALTER TABLE ONLY public.primary_goals
    ADD CONSTRAINT primary_goals_pkey PRIMARY KEY (owner_id, language);

CREATE INDEX primary_goals_book_idx ON public.primary_goals USING btree (book_id);

ALTER TABLE ONLY public.primary_goals
    ADD CONSTRAINT primary_goals_owner_id_book_id_fkey FOREIGN KEY (owner_id, book_id) REFERENCES public.books(owner_id, id) ON DELETE CASCADE;

ALTER TABLE ONLY public.primary_goals
    ADD CONSTRAINT primary_goals_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;

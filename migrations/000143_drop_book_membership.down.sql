-- Recreate book_membership at the shape migration 000001 shipped, for the
-- previous release to read after a development or recovery rollback (ADR 0167
-- decision 6, ticket #3537): its columns, both checks, the owner/book primary
-- key and the cascading foreign key to books. The rows are rebuilt, not
-- restored: one active row per Book, with the Book's creation time as
-- activated_at, because a Book, once it exists, is in Reading. The original
-- created_at is not recoverable and takes the column default. Down is not a
-- destructive production rollback path (AGENTS.md, ADR 0038).
CREATE TABLE public.book_membership (
    owner_id uuid NOT NULL,
    book_id uuid NOT NULL,
    state text NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    activated_at timestamptz,
    removed_at timestamptz,
    CONSTRAINT book_membership_check CHECK (((state = 'active'::text) = (removed_at IS NULL))),
    CONSTRAINT book_membership_state_check CHECK ((state = ANY (ARRAY['active'::text, 'removed'::text])))
);

ALTER TABLE ONLY public.book_membership
    ADD CONSTRAINT book_membership_pkey PRIMARY KEY (owner_id, book_id);

ALTER TABLE ONLY public.book_membership
    ADD CONSTRAINT book_membership_owner_id_book_id_fkey FOREIGN KEY (owner_id, book_id) REFERENCES public.books(owner_id, id) ON DELETE CASCADE;

INSERT INTO public.book_membership (owner_id, book_id, state, activated_at)
SELECT owner_id, id, 'active', created_at
FROM public.books;

-- Push a book from Calibre into a new To Read Book (#2939, ADR 0144, ADR 0142).
--
-- Four structural changes, no data backfill, nothing rewritten:
--
-- 1. The Calibre-book alias kind. A Book pushed from Calibre carries an alias
--    whose value is the Calibre book UUID and which names no connection, like a
--    strong bibliographic alias. The alias-type check and the connection
--    contract learn the new kind, and a unique index keeps one Book per owner
--    and UUID. (book_aliases_strong_bibliographic_identity already makes every
--    connection-less (owner, namespace, value) unique; the dedicated index
--    states the Calibre identity on its own so it does not depend on a
--    namespace string.)
--
-- 2. Library files. A Library file is the EPUB exactly as pushed, kept on the
--    Library file directory under its SHA-256. A Book has at most one pending
--    file (accepted, not yet prepared) and one current file (the one its
--    current content revision was imported from). The file records its Document
--    digest (32 lower-case hex, as ADR 0142 records for revisions), size,
--    receipt time and the Calibre library that pushed it. The content revision
--    reference lives here, on the file, set when the pending file becomes
--    current: source_content_revisions is immutable but for a NULL Document
--    digest (000084), and deleting a superseded file must not touch a revision.
--    The pushing library is not cascaded: nothing deletes a Calibre library.
--
-- 3. Push provenance. For each Book, the Calibre library that last pushed it
--    and when. Its presence is also the marker that the Book's metadata now
--    comes from pushes.
--
-- 4. A preparation failure for a Library file has no Catalog entry. The
--    provenance check of book_preparation_failures allowed an entry-less row
--    only at the entry stage; it now also allows one at fetch, source and
--    import, which is where a Library file's preparation can fail. Rows that
--    satisfied the old check still satisfy the new one.
--
-- Forward-only in production (ADR 0038, ADR 0070). The down migration is a
-- development convenience, not a supported production rollback.
ALTER TABLE public.book_aliases
    DROP CONSTRAINT book_aliases_alias_type_check,
    ADD CONSTRAINT book_aliases_alias_type_check
        CHECK (alias_type = ANY (ARRAY['catalog_entry'::text, 'strong_bibliographic'::text, 'calibre_book'::text]));

ALTER TABLE public.book_aliases
    DROP CONSTRAINT book_aliases_connection_contract,
    ADD CONSTRAINT book_aliases_connection_contract
        CHECK (((alias_type = 'catalog_entry'::text) AND (connection_id IS NOT NULL))
            OR ((alias_type = ANY (ARRAY['strong_bibliographic'::text, 'calibre_book'::text])) AND (connection_id IS NULL)));

CREATE UNIQUE INDEX book_aliases_calibre_book_identity
    ON public.book_aliases USING btree (owner_id, value) WHERE (alias_type = 'calibre_book'::text);

-- A Library file and a push provenance row name a Calibre library of their own
-- owner: the foreign keys are composite on (id, owner_id).
ALTER TABLE public.calibre_libraries
    ADD CONSTRAINT calibre_libraries_id_owner_key UNIQUE (id, owner_id);

CREATE TABLE public.library_files (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    book_id uuid NOT NULL,
    state text NOT NULL,
    sha256 text NOT NULL,
    document_digest text NOT NULL,
    size_bytes bigint NOT NULL,
    received_at timestamptz DEFAULT now() NOT NULL,
    calibre_library_id uuid NOT NULL,
    content_revision_id uuid,
    CONSTRAINT library_files_pkey PRIMARY KEY (id),
    CONSTRAINT library_files_state_check CHECK (state = ANY (ARRAY['pending'::text, 'current'::text])),
    CONSTRAINT library_files_sha256_check CHECK (sha256 ~ '^[0-9a-f]{64}$'::text),
    CONSTRAINT library_files_document_digest_check CHECK (document_digest ~ '^[0-9a-f]{32}$'::text),
    CONSTRAINT library_files_size_check CHECK (size_bytes > 0),
    CONSTRAINT library_files_revision_check CHECK ((state = 'pending'::text) = (content_revision_id IS NULL)),
    CONSTRAINT library_files_book_fkey FOREIGN KEY (owner_id, book_id) REFERENCES public.books(owner_id, id) ON DELETE CASCADE,
    CONSTRAINT library_files_calibre_library_fkey FOREIGN KEY (calibre_library_id, owner_id) REFERENCES public.calibre_libraries(id, owner_id),
    CONSTRAINT library_files_revision_fkey FOREIGN KEY (owner_id, content_revision_id) REFERENCES public.source_content_revisions(owner_id, revision_id)
);
CREATE UNIQUE INDEX library_files_book_state_key ON public.library_files USING btree (book_id, state);
CREATE INDEX library_files_sha256_idx ON public.library_files USING btree (sha256);

CREATE TABLE public.book_push_provenance (
    owner_id uuid NOT NULL,
    book_id uuid NOT NULL,
    calibre_library_id uuid NOT NULL,
    pushed_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT book_push_provenance_pkey PRIMARY KEY (owner_id, book_id),
    CONSTRAINT book_push_provenance_book_fkey FOREIGN KEY (owner_id, book_id) REFERENCES public.books(owner_id, id) ON DELETE CASCADE,
    CONSTRAINT book_push_provenance_calibre_library_fkey FOREIGN KEY (calibre_library_id, owner_id) REFERENCES public.calibre_libraries(id, owner_id)
);

ALTER TABLE public.book_preparation_failures
    DROP CONSTRAINT book_preparation_failures_provenance_check,
    ADD CONSTRAINT book_preparation_failures_provenance_check
        CHECK (((reading_unit_key IS NOT NULL) AND (definition_revision IS NOT NULL) AND (connection_id IS NULL) AND (entry_identifier IS NULL))
            OR ((reading_unit_key IS NULL) AND (definition_revision IS NULL)
                AND (((connection_id IS NOT NULL) AND (entry_identifier IS NOT NULL))
                  OR ((connection_id IS NULL) AND (entry_identifier IS NULL)
                      AND (stage = ANY (ARRAY['entry'::text, 'fetch'::text, 'source'::text, 'import'::text]))))));

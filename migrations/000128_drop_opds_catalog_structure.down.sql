-- Recreate the retired OPDS catalog structure at the shape migration 000128
-- found (spec #3020, ticket #3163; ADR 0038, ADR 0070). Development and
-- recovery convenience only, not a supported production rollback: the three
-- tables were already empty, so no data is restored. It rebuilds each table
-- with its primary key, checks, foreign keys, indexes and column comments, and
-- leaves them empty. The connection foreign keys of book_aliases (000125) and
-- book_preparation_failures (000126) are recreated by their own down
-- migrations after this one.
CREATE TABLE public.opds_connections (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name text NOT NULL,
    url text NOT NULL,
    username text DEFAULT ''::text NOT NULL,
    password_encrypted bytea DEFAULT '\x'::bytea NOT NULL,
    language text NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    owner_id uuid
);

ALTER TABLE ONLY public.opds_connections
    ADD CONSTRAINT opds_connections_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.opds_connections
    ADD CONSTRAINT opds_connections_owner_id_id_key UNIQUE (owner_id, id);

ALTER TABLE ONLY public.opds_connections
    ADD CONSTRAINT opds_connections_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;

CREATE INDEX opds_connections_owner_id_idx ON public.opds_connections USING btree (owner_id);

CREATE UNIQUE INDEX opds_connections_owner_name_key ON public.opds_connections USING btree (owner_id, name) WHERE (owner_id IS NOT NULL);

COMMENT ON COLUMN public.opds_connections.password_encrypted IS 'AES-256-GCM ciphertext (nonce prefixed), encrypted by MOUSEION_SECRET';

CREATE TABLE public.catalogue_entries (
    connection_id uuid NOT NULL,
    entry_identifier text NOT NULL,
    title text NOT NULL,
    author text DEFAULT ''::text NOT NULL,
    language_tag text NOT NULL,
    cover_href text DEFAULT ''::text NOT NULL,
    cover_media_type text DEFAULT ''::text NOT NULL,
    epub_href text NOT NULL,
    last_seen_sync timestamptz NOT NULL,
    CONSTRAINT catalogue_entries_pkey PRIMARY KEY (connection_id, entry_identifier),
    CONSTRAINT catalogue_entries_connection_fkey FOREIGN KEY (connection_id) REFERENCES public.opds_connections(id) ON DELETE CASCADE,
    CONSTRAINT catalogue_entries_identifier_nonempty CHECK ((btrim(entry_identifier) <> ''::text)),
    CONSTRAINT catalogue_entries_title_nonempty CHECK ((btrim(title) <> ''::text)),
    CONSTRAINT catalogue_entries_language_nonempty CHECK ((btrim(language_tag) <> ''::text)),
    CONSTRAINT catalogue_entries_epub_nonempty CHECK ((btrim(epub_href) <> ''::text))
);

CREATE INDEX catalogue_entries_connection_title_idx
    ON public.catalogue_entries (connection_id, title, author, entry_identifier);

CREATE TABLE public.catalogue_sync_status (
    owner_id uuid NOT NULL,
    connection_id uuid NOT NULL,
    state text NOT NULL,
    last_synced_at timestamptz,
    last_upserted_count integer DEFAULT 0 NOT NULL,
    last_error text DEFAULT ''::text NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT catalogue_sync_status_state_check CHECK ((state = ANY (ARRAY['syncing'::text, 'synced'::text, 'failed'::text])))
);

ALTER TABLE ONLY public.catalogue_sync_status
    ADD CONSTRAINT catalogue_sync_status_pkey PRIMARY KEY (owner_id, connection_id);

ALTER TABLE ONLY public.catalogue_sync_status
    ADD CONSTRAINT catalogue_sync_status_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.opds_connections(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.catalogue_sync_status
    ADD CONSTRAINT catalogue_sync_status_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;

COMMENT ON COLUMN public.catalogue_sync_status.last_upserted_count IS 'Books added or updated by the most recent successful sync; zero means the collection was already current.';

-- Development and recovery convenience only (ADR 0038, ADR 0070). This
-- reverses migration 000127: it renames the per-Book cover table back to
-- book_pushed_covers, recreates the Catalog-entry selection pointer and the
-- per-entry image table empty at their shapes at migration 000066, and restores
-- the book_cover_states definition migration 000125 left, which reads both
-- again. The selection data the up migration dropped is not restored, so this
-- restores the schema, not the retired rows; forward-only in production, and a
-- production rollback restores the pre-migration backup instead.
ALTER TABLE public.book_covers RENAME TO book_pushed_covers;
ALTER TABLE public.book_pushed_covers RENAME CONSTRAINT book_covers_pkey TO book_pushed_covers_pkey;
ALTER TABLE public.book_pushed_covers RENAME CONSTRAINT book_covers_book_fkey TO book_pushed_covers_book_fkey;
ALTER TABLE public.book_pushed_covers RENAME CONSTRAINT book_covers_data_check TO book_pushed_covers_data_check;

CREATE TABLE public.catalog_entry_covers (
    owner_id uuid NOT NULL,
    connection_id uuid NOT NULL,
    entry_identifier text NOT NULL,
    state text NOT NULL,
    advertised_at timestamptz NOT NULL,
    media_type text,
    width integer,
    height integer,
    content_hash text,
    bytes bytea,
    fetched_at timestamptz,
    failure_reason text,
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT catalog_entry_covers_pkey PRIMARY KEY (owner_id, connection_id, entry_identifier),
    CONSTRAINT catalog_entry_covers_identifier_nonempty CHECK ((btrim(entry_identifier) <> ''::text)),
    CONSTRAINT catalog_entry_covers_state_check CHECK (state = ANY (ARRAY['pending'::text, 'available'::text, 'unavailable'::text])),
    CONSTRAINT catalog_entry_covers_state_data_check CHECK ((((state = 'available'::text) AND (bytes IS NOT NULL) AND (octet_length(bytes) > 0) AND (btrim(COALESCE(media_type, ''::text)) <> ''::text) AND (width > 0) AND (height > 0) AND (btrim(COALESCE(content_hash, ''::text)) <> ''::text)) OR ((state <> 'available'::text) AND (bytes IS NULL))))
);

CREATE TABLE public.book_covers (
    owner_id uuid NOT NULL,
    book_id uuid NOT NULL,
    selected_connection_id uuid NOT NULL,
    selected_source_identifier text NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT book_covers_pkey PRIMARY KEY (owner_id, book_id),
    CONSTRAINT book_covers_owner_book_fkey FOREIGN KEY (owner_id, book_id) REFERENCES public.books(owner_id, id) ON DELETE CASCADE,
    CONSTRAINT book_covers_selected_entry_fkey FOREIGN KEY (owner_id, selected_connection_id, selected_source_identifier) REFERENCES public.catalog_entry_covers(owner_id, connection_id, entry_identifier)
);

CREATE INDEX book_covers_selected_entry_idx
    ON public.book_covers (owner_id, selected_connection_id, selected_source_identifier);

CREATE OR REPLACE VIEW public.book_cover_states AS
 SELECT b.owner_id,
    b.id AS book_id,
    COALESCE(
        CASE WHEN pc.book_id IS NOT NULL THEN 'available' END,
        CASE WHEN pp.book_id IS NULL AND bc.book_id IS NOT NULL THEN sc.state END,
        ( SELECT CASE WHEN bool_or(c.state = 'pending') THEN 'pending' ELSE 'unavailable' END
            FROM public.book_aliases a
              JOIN public.catalog_entry_covers c ON c.owner_id = a.owner_id AND c.entry_identifier = a.value
           WHERE pp.book_id IS NULL AND bc.book_id IS NULL AND a.owner_id = b.owner_id AND a.book_id = b.id
             AND a.alias_type = 'catalog_entry' AND a.namespace = 'source_identifier' AND c.state IN ('pending', 'unavailable')
           HAVING count(*) > 0 ),
        'none') AS state,
    CASE WHEN pc.book_id IS NOT NULL THEN pc.width WHEN pp.book_id IS NULL AND sc.state = 'available' THEN COALESCE(sc.width, 0) ELSE 0 END AS width,
    CASE WHEN pc.book_id IS NOT NULL THEN pc.height WHEN pp.book_id IS NULL AND sc.state = 'available' THEN COALESCE(sc.height, 0) ELSE 0 END AS height
   FROM public.books b
     LEFT JOIN public.book_pushed_covers pc ON pc.owner_id = b.owner_id AND pc.book_id = b.id
     LEFT JOIN public.book_push_provenance pp ON pp.owner_id = b.owner_id AND pp.book_id = b.id
     LEFT JOIN public.book_covers bc ON bc.owner_id = b.owner_id AND bc.book_id = b.id
     LEFT JOIN public.catalog_entry_covers sc ON sc.owner_id = bc.owner_id AND sc.connection_id = bc.selected_connection_id AND sc.entry_identifier = bc.selected_source_identifier;

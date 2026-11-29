-- A pushed Book's cover (#2946, ADR 0144, ADR 0077, ADR 0130).
--
-- A push from Calibre may carry the book's cover. It is normalized under the
-- same bounds as a Catalog cover and kept per Book, in its own table: a pushed
-- image belongs to the Book, not to a Catalog entry (catalog_entry_covers is
-- keyed by entry), and book_covers stays the Catalog-entry selection pointer.
-- A row exists only while the Book has a usable pushed image, so there is no
-- state column; a later push with a cover replaces the row, a push without one
-- leaves it. Deleting the Book deletes its row.
--
-- A Book with a pushed cover presents it ahead of any Catalog-entry cover:
-- book_cover_states gains the pushed image as its first branch. The view keeps
-- its columns, so my_books_evidence (which reads it) needs no change.
--
-- Structural only; no backfill. Forward-only in production (ADR 0038, ADR
-- 0070). The down migration is a development convenience.
CREATE TABLE public.book_pushed_covers (
    owner_id uuid NOT NULL,
    book_id uuid NOT NULL,
    media_type text NOT NULL,
    width integer NOT NULL,
    height integer NOT NULL,
    content_hash text NOT NULL,
    bytes bytea NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT book_pushed_covers_pkey PRIMARY KEY (owner_id, book_id),
    CONSTRAINT book_pushed_covers_book_fkey FOREIGN KEY (owner_id, book_id) REFERENCES public.books(owner_id, id) ON DELETE CASCADE,
    CONSTRAINT book_pushed_covers_data_check CHECK ((octet_length(bytes) > 0) AND (btrim(media_type) <> ''::text) AND (width > 0) AND (height > 0) AND (btrim(content_hash) <> ''::text))
);

CREATE OR REPLACE VIEW public.book_cover_states AS
 SELECT b.owner_id,
    b.id AS book_id,
    COALESCE(
        CASE WHEN pc.book_id IS NOT NULL THEN 'available' END,
        CASE WHEN bc.book_id IS NOT NULL THEN sc.state END,
        ( SELECT CASE WHEN bool_or(c.state = 'pending') THEN 'pending' ELSE 'unavailable' END
            FROM public.book_aliases a
              JOIN public.catalog_entry_covers c ON c.owner_id = a.owner_id AND c.connection_id = a.connection_id AND c.entry_identifier = a.value
           WHERE bc.book_id IS NULL AND a.owner_id = b.owner_id AND a.book_id = b.id
             AND a.connection_id IS NOT NULL AND a.namespace = 'source_identifier' AND c.state IN ('pending', 'unavailable')
           HAVING count(*) > 0 ),
        'none') AS state,
    CASE WHEN pc.book_id IS NOT NULL THEN pc.width WHEN sc.state = 'available' THEN COALESCE(sc.width, 0) ELSE 0 END AS width,
    CASE WHEN pc.book_id IS NOT NULL THEN pc.height WHEN sc.state = 'available' THEN COALESCE(sc.height, 0) ELSE 0 END AS height
   FROM public.books b
     LEFT JOIN public.book_pushed_covers pc ON pc.owner_id = b.owner_id AND pc.book_id = b.id
     LEFT JOIN public.book_covers bc ON bc.owner_id = b.owner_id AND bc.book_id = b.id
     LEFT JOIN public.catalog_entry_covers sc ON sc.owner_id = bc.owner_id AND sc.connection_id = bc.selected_connection_id AND sc.entry_identifier = bc.selected_source_identifier;

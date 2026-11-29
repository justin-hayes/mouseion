-- Two review fixes for the push from Calibre (spec #2934, ADR 0144).
--
-- 1. A pushed Book never shows a Catalog-entry cover. Pushes alone own its
--    cover; one it has none of shows none, even when it selected an entry's
--    image before its first push. book_cover_states drops the Catalog-entry
--    branches for a Book with push provenance. The view keeps its columns, so
--    my_books_evidence (which reads it) needs no change.
--
-- 2. A push finds the Book added from a Calibre-Web entry whose identifier is
--    urn:uuid:<uuid> by an index. Entry identifiers are stored as the Catalog
--    sent them, so the case-insensitive match is served by a functional index
--    on lower(value) for catalog-entry identifiers.
--
-- Structural only; no backfill. Forward-only in production (ADR 0038, ADR
-- 0070). The down migration is a development convenience.
CREATE OR REPLACE VIEW public.book_cover_states AS
 SELECT b.owner_id,
    b.id AS book_id,
    COALESCE(
        CASE WHEN pc.book_id IS NOT NULL THEN 'available' END,
        CASE WHEN pp.book_id IS NULL AND bc.book_id IS NOT NULL THEN sc.state END,
        ( SELECT CASE WHEN bool_or(c.state = 'pending') THEN 'pending' ELSE 'unavailable' END
            FROM public.book_aliases a
              JOIN public.catalog_entry_covers c ON c.owner_id = a.owner_id AND c.connection_id = a.connection_id AND c.entry_identifier = a.value
           WHERE pp.book_id IS NULL AND bc.book_id IS NULL AND a.owner_id = b.owner_id AND a.book_id = b.id
             AND a.connection_id IS NOT NULL AND a.namespace = 'source_identifier' AND c.state IN ('pending', 'unavailable')
           HAVING count(*) > 0 ),
        'none') AS state,
    CASE WHEN pc.book_id IS NOT NULL THEN pc.width WHEN pp.book_id IS NULL AND sc.state = 'available' THEN COALESCE(sc.width, 0) ELSE 0 END AS width,
    CASE WHEN pc.book_id IS NOT NULL THEN pc.height WHEN pp.book_id IS NULL AND sc.state = 'available' THEN COALESCE(sc.height, 0) ELSE 0 END AS height
   FROM public.books b
     LEFT JOIN public.book_pushed_covers pc ON pc.owner_id = b.owner_id AND pc.book_id = b.id
     LEFT JOIN public.book_push_provenance pp ON pp.owner_id = b.owner_id AND pp.book_id = b.id
     LEFT JOIN public.book_covers bc ON bc.owner_id = b.owner_id AND bc.book_id = b.id
     LEFT JOIN public.catalog_entry_covers sc ON sc.owner_id = bc.owner_id AND sc.connection_id = bc.selected_connection_id AND sc.entry_identifier = bc.selected_source_identifier;

CREATE INDEX book_aliases_catalogue_entry_lower_value
    ON public.book_aliases USING btree (owner_id, lower(value))
    WHERE (alias_type = 'catalog_entry'::text AND namespace = 'source_identifier'::text);

-- Development convenience only; production migrations are forward-only (ADR 0038, ADR 0070).
DROP INDEX public.book_aliases_catalogue_entry_lower_value;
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

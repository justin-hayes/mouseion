-- Recreate the catalog-entry Book alias structure at the shape migration 000125
-- found (spec #3020, ticket #3160; ADR 0038, ADR 0070). Development and
-- recovery convenience only, not a supported production rollback: the dropped
-- alias type was already empty, so no alias data is restored. It rebuilds the
-- column, the two CHECK constraints, the connection foreign key, the three
-- indexes and the book_cover_states definition that reads connection_id.
--
-- The connection table and its rows are not touched: 000111 deleted the rows
-- and this down migration restores only the alias structure that named them.
ALTER TABLE public.book_aliases
    ADD COLUMN connection_id uuid;

DROP INDEX public.book_aliases_identity;

CREATE UNIQUE INDEX book_aliases_strong_bibliographic_identity
    ON public.book_aliases USING btree (owner_id, namespace, value)
    WHERE (connection_id IS NULL);

CREATE UNIQUE INDEX book_aliases_catalogue_entry_identity
    ON public.book_aliases USING btree (owner_id, connection_id, namespace, value)
    WHERE (connection_id IS NOT NULL);

CREATE INDEX book_aliases_catalogue_entry_lower_value
    ON public.book_aliases USING btree (owner_id, lower(value))
    WHERE (alias_type = 'catalog_entry'::text AND namespace = 'source_identifier'::text);

ALTER TABLE public.book_aliases
    DROP CONSTRAINT book_aliases_alias_type_check,
    ADD CONSTRAINT book_aliases_alias_type_check
        CHECK (alias_type = ANY (ARRAY['catalog_entry'::text, 'strong_bibliographic'::text, 'calibre_book'::text])),
    ADD CONSTRAINT book_aliases_connection_contract
        CHECK (((alias_type = 'catalog_entry'::text) AND (connection_id IS NOT NULL))
            OR ((alias_type = ANY (ARRAY['strong_bibliographic'::text, 'calibre_book'::text])) AND (connection_id IS NULL))),
    ADD CONSTRAINT book_aliases_connection_fkey
        FOREIGN KEY (connection_id) REFERENCES public.opds_connections(id) ON DELETE CASCADE;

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

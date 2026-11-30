-- Forward-only in production (ADR 0038, ADR 0070). This down migration is a
-- development and recovery convenience: it deletes every calibre_book alias
-- whose Book has no push provenance. A push writes provenance in the same
-- transaction as its alias, so today those are exactly the aliases the up
-- migration created; a calibre_book alias made any other way without
-- provenance would be deleted too. Catalog-entry aliases are not touched, so a
-- re-run starts clean. It must not be run after #3011's migration has deleted
-- the catalog-entry aliases, which would leave those Books with no identity a
-- push recognises.
DELETE FROM public.book_aliases a
 WHERE a.alias_type = 'calibre_book'
   AND NOT EXISTS (SELECT 1 FROM public.book_push_provenance p
                    WHERE p.owner_id = a.owner_id AND p.book_id = a.book_id);

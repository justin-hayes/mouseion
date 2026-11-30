-- Forward-only in production (ADR 0038, ADR 0070). This down migration is a
-- development and recovery convenience: it removes the Calibre book aliases
-- the up migration created, which are the ones on Books with no push
-- provenance (a push writes provenance in the same transaction as its alias),
-- and nothing else, so a re-run starts clean. It must not be run once a Book
-- has been pushed without provenance (such an alias would be removed too), nor
-- after #3011's migration has deleted the catalog-entry aliases, which would
-- leave those Books with no identity a push recognises.
DELETE FROM public.book_aliases a
 WHERE a.alias_type = 'calibre_book'
   AND NOT EXISTS (SELECT 1 FROM public.book_push_provenance p
                    WHERE p.owner_id = a.owner_id AND p.book_id = a.book_id);

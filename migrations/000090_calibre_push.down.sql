-- Development convenience only; production migrations are forward-only (ADR 0038, ADR 0070).
DELETE FROM public.book_preparation_failures
 WHERE connection_id IS NULL AND reading_unit_key IS NULL AND stage <> 'entry';
ALTER TABLE public.book_preparation_failures
    DROP CONSTRAINT book_preparation_failures_provenance_check,
    ADD CONSTRAINT book_preparation_failures_provenance_check
        CHECK ((((reading_unit_key IS NOT NULL) AND (definition_revision IS NOT NULL) AND (connection_id IS NULL) AND (entry_identifier IS NULL)) OR ((reading_unit_key IS NULL) AND (definition_revision IS NULL) AND (((connection_id IS NOT NULL) AND (entry_identifier IS NOT NULL)) OR ((connection_id IS NULL) AND (entry_identifier IS NULL) AND (stage = 'entry'::text))))));
DROP TABLE public.book_push_provenance;
DROP TABLE public.library_files;
ALTER TABLE public.calibre_libraries DROP CONSTRAINT calibre_libraries_id_owner_key;
DROP INDEX public.book_aliases_calibre_book_identity;
DELETE FROM public.book_aliases WHERE alias_type = 'calibre_book';
ALTER TABLE public.book_aliases
    DROP CONSTRAINT book_aliases_connection_contract,
    ADD CONSTRAINT book_aliases_connection_contract
        CHECK ((((alias_type = 'catalog_entry'::text) AND (connection_id IS NOT NULL)) OR ((alias_type = 'strong_bibliographic'::text) AND (connection_id IS NULL))));
ALTER TABLE public.book_aliases
    DROP CONSTRAINT book_aliases_alias_type_check,
    ADD CONSTRAINT book_aliases_alias_type_check
        CHECK ((alias_type = ANY (ARRAY['catalog_entry'::text, 'strong_bibliographic'::text])));

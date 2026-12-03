-- Development convenience only (ADR 0038, ADR 0070). This recreates the two
-- nullable identity columns, the two checks that constrain them and the
-- connection foreign key in their shape at migration 000092. Every recreated
-- value stays NULL: the up migration discarded the identities and this down
-- migration cannot restore them. Forward-only in production; a production
-- rollback restores the pre-migration backup instead.
ALTER TABLE public.book_preparation_failures
    DROP CONSTRAINT book_preparation_failures_provenance_check,
    ADD COLUMN connection_id uuid,
    ADD COLUMN entry_identifier text;

ALTER TABLE public.book_preparation_failures
    ADD CONSTRAINT book_preparation_failures_entry_pair_check CHECK (((connection_id IS NULL) = (entry_identifier IS NULL))),
    ADD CONSTRAINT book_preparation_failures_entry_identifier_check CHECK ((entry_identifier IS NULL OR btrim(entry_identifier) <> ''::text)),
    ADD CONSTRAINT book_preparation_failures_provenance_check
        CHECK (((reading_unit_key IS NOT NULL) AND (definition_revision IS NOT NULL) AND (connection_id IS NULL) AND (entry_identifier IS NULL))
            OR ((reading_unit_key IS NULL) AND (definition_revision IS NULL)
                AND (((connection_id IS NOT NULL) AND (entry_identifier IS NOT NULL))
                  OR ((connection_id IS NULL) AND (entry_identifier IS NULL)
                      AND (stage = ANY (ARRAY['entry'::text, 'fetch'::text, 'source'::text, 'import'::text])))))),
    ADD CONSTRAINT book_preparation_failures_owner_connection_fkey
        FOREIGN KEY (owner_id, connection_id) REFERENCES public.opds_connections(owner_id, id) ON DELETE CASCADE;

-- Retire the catalog-entry Book alias (spec #3020, ticket #3160; ADR 0147
-- decision 6). Catalog connections are retired, their data was deleted by
-- 000111, and a Book alias now names only a strong bibliographic identity, a
-- calibre_book identity, or nothing. Structural only: no rows are rewritten.
--
-- Guard: the catalog_entry alias type is removed, so the migration refuses to
-- run while any alias of that type remains. 000111 deleted every one with its
-- connection; a row that survives names a connection that is gone, and there
-- is no connection to preserve it against. Raise before any DDL so the whole
-- transaction rolls back.
--
-- What it does, in this order, in one transaction:
--   1. Replaces book_cover_states (000094 definition) without reading
--      book_aliases.connection_id, keeping the same columns for
--      my_books_evidence and the cover queries. The Catalog-entry branch stays
--      until 000127 removes the entry cover store; with no catalog_entry alias
--      left it matches nothing, so its join is owner-scoped only.
--   2. Drops the column's dependent index book_aliases_catalogue_entry_identity,
--      the lookup index book_aliases_catalogue_entry_lower_value, and the
--      partial book_aliases_strong_bibliographic_identity.
--   3. Drops book_aliases_connection_contract, recreates
--      book_aliases_alias_type_check without catalog_entry, drops
--      book_aliases_connection_fkey, and drops book_aliases.connection_id.
--   4. Creates the plain unique index book_aliases_identity on
--      (owner_id, namespace, value), the replacement for the partial
--      strong-bibliographic index now that every alias is unscoped.
--   5. Verifies the result and raises, rolling everything back, if any removed
--      object remains or the replacement index is missing.
--
-- Compatibility boundary (ADR 0038): stop every old server and worker before
-- the new binary's startup runs this migration, and never restart an old
-- binary against the migrated schema. An old binary writes
-- book_aliases.connection_id and can insert the catalog_entry alias type, both
-- of which this migration removes.
--
-- Ownership: the release operator, through the normal startup migration pass.
-- Expected impact: DROP INDEX and ALTER TABLE take an ACCESS EXCLUSIVE lock on
-- book_aliases for the length of this transaction; the table holds one alias
-- per known bibliographic identity, so the work is short. Replacing the view
-- changes no rows and keeps its dependent my_books_evidence valid.
--
-- Idempotent and safe to retry: not restartable in place (the dropped objects
-- no longer exist), but the migration runs as one transaction, so a failure
-- leaves the schema unchanged apart from golang-migrate's dirty version. Fix
-- the reported cause and `migrate force 124` (the migration before 125), then
-- migrate up again.
--
-- Failure detection: the guard raises with the remaining catalog_entry alias
-- count; any other error aborts the whole transaction. The verification at the
-- end checks that connection_id and its objects are gone and the replacement
-- index exists, and the NOTICE records the kept alias count.
--
-- Recovery and rollback: forward-only in production (ADR 0038, ADR 0070); the
-- down migration is a development and recovery convenience that recreates the
-- column, constraints, indexes and view empty. It restores no data, and none
-- is lost here: no catalog_entry alias may exist for this migration to run.
DO $$
DECLARE
    catalog_aliases bigint;
BEGIN
    SELECT count(*) INTO catalog_aliases FROM public.book_aliases WHERE alias_type = 'catalog_entry';
    IF catalog_aliases <> 0 THEN
        RAISE EXCEPTION 'migration 125: % catalog_entry aliases remain; they must be deleted before the alias type can be retired', catalog_aliases;
    END IF;
END
$$;

-- Stop reading book_aliases.connection_id before the column is dropped. The
-- Catalog-entry branch matches no row after the guard above; 000127 removes it
-- with the entry cover store.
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

DROP INDEX public.book_aliases_catalogue_entry_identity;
DROP INDEX public.book_aliases_catalogue_entry_lower_value;
DROP INDEX public.book_aliases_strong_bibliographic_identity;

ALTER TABLE public.book_aliases
    DROP CONSTRAINT book_aliases_connection_contract;

ALTER TABLE public.book_aliases
    DROP CONSTRAINT book_aliases_alias_type_check;

ALTER TABLE public.book_aliases
    ADD CONSTRAINT book_aliases_alias_type_check
        CHECK (alias_type = ANY (ARRAY['strong_bibliographic'::text, 'calibre_book'::text]));

ALTER TABLE public.book_aliases
    DROP CONSTRAINT book_aliases_connection_fkey;

ALTER TABLE public.book_aliases
    DROP COLUMN connection_id;

CREATE UNIQUE INDEX book_aliases_identity
    ON public.book_aliases USING btree (owner_id, namespace, value);

DO $$
DECLARE
    aliases_after bigint;
    remaining bigint;
BEGIN
    SELECT count(*) INTO remaining
      FROM information_schema.columns
     WHERE table_schema = 'public' AND table_name = 'book_aliases' AND column_name = 'connection_id';
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 125: book_aliases.connection_id still exists';
    END IF;
    SELECT count(*) INTO remaining
      FROM pg_constraint
     WHERE conname = 'book_aliases_connection_contract';
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 125: book_aliases_connection_contract still exists';
    END IF;
    SELECT count(*) INTO remaining
      FROM pg_indexes
     WHERE schemaname = 'public' AND indexname IN (
         'book_aliases_catalogue_entry_identity',
         'book_aliases_catalogue_entry_lower_value',
         'book_aliases_strong_bibliographic_identity');
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 125: % retired book_aliases indexes remain', remaining;
    END IF;
    SELECT count(*) INTO remaining
      FROM pg_indexes
     WHERE schemaname = 'public' AND indexname = 'book_aliases_identity' AND indexdef LIKE '%UNIQUE%';
    IF remaining <> 1 THEN
        RAISE EXCEPTION 'migration 125: book_aliases_identity is missing or not unique';
    END IF;
    SELECT count(*) INTO aliases_after FROM public.book_aliases;
    RAISE NOTICE 'migration 125: catalog-entry alias type retired; % aliases kept', aliases_after;
END
$$;

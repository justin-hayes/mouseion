-- Retire the Catalog-entry cover selection (ADR 0147 decisions 5 and 6, spec
-- #3020, ticket #3162). STRUCTURAL only: the selection pointer and the
-- per-entry image store go, the per-Book cover table takes their name, and
-- book_cover_states stops reading them; no other row changes. Migration 000124
-- copied every available selected image onto its Book, so a Book's cover now
-- lives only on the Book.
--
-- Guard, before any DDL: a never-pushed Book whose selected Catalog-entry image
-- is available must already have its per-Book row (000124's completion
-- signal). Without it, dropping the selection would silently lose the only
-- image the Book can show, so the migration refuses to run and rolls back.
-- Books with a pending or unavailable selection have no image to lose; they
-- report no cover after this migration, exactly as they show none now.
--
-- What it does, in this order, in one transaction:
--   1. Replaces book_cover_states with a definition that reads only
--      book_pushed_covers, keeping its columns so my_books_evidence (which
--      reads it) and the cover queries stay valid. This must happen before the
--      tables drop, because the current view reads both of them.
--   2. Drops the book_covers selection pointer and catalog_entry_covers.
--   3. Renames book_pushed_covers to book_covers, and its primary-key,
--      foreign-key and check constraints to match.
--   4. Replaces book_cover_states again so the stored definition reads the
--      renamed table.
--   5. Verifies the result and raises, rolling everything back, if an old
--      object remains or the renamed table is not in the pushed shape.
--
-- Compatibility boundary (ADR 0038): stop every old server and worker before
-- the new binary's startup runs this migration, and never restart an old
-- binary against the migrated schema. An old binary resolves covers through
-- the book_covers selection pointer and writes cover bytes to
-- book_pushed_covers; the first table loses its selection columns and the
-- second is renamed to book_covers, so an old binary's reads and writes fail
-- or target the wrong shape.
--
-- Ownership: the release operator, through the normal startup migration pass.
-- Expected impact: two CREATE OR REPLACE VIEW statements and two DROP TABLEs
-- (catalog_entry_covers holds no more rows than the entries a Book selected)
-- followed by ALTER TABLE RENAME and three RENAME CONSTRAINTs, all in one
-- transaction. The drops hold ACCESS EXCLUSIVE on the two tables, the renames
-- a brief lock on the per-Book table; neither rewrites rows.
--
-- Idempotent and safe to retry: not restartable in place (the dropped objects
-- no longer exist), but the whole migration is one transaction, so a failure
-- leaves the schema unchanged apart from golang-migrate's dirty version. Fix
-- the reported cause and `migrate force 126` (the migration before 127), then
-- migrate up again.
--
-- Failure detection: the guard raises with the count of Books that would lose
-- an available image; any other error aborts the whole transaction, and the
-- verification at the end checks the dropped and renamed objects. The NOTICE
-- records how many Books keep a cover.
--
-- Recovery and rollback: forward-only in production (ADR 0038, ADR 0070); the
-- down migration is a development and recovery convenience that recreates the
-- selection and entry-image tables empty and reverses the rename, so it
-- restores the schema, not the dropped selection data. A database backup taken
-- before the release remains the only recovery for that data.
DO $$
DECLARE
    uncovered bigint;
BEGIN
    SELECT count(*) INTO uncovered
      FROM public.book_covers bc
      JOIN public.catalog_entry_covers sc
        ON sc.owner_id = bc.owner_id
       AND sc.connection_id = bc.selected_connection_id
       AND sc.entry_identifier = bc.selected_source_identifier
     WHERE sc.state = 'available'
       AND NOT EXISTS (SELECT 1 FROM public.book_push_provenance pp
                        WHERE pp.owner_id = bc.owner_id AND pp.book_id = bc.book_id)
       AND NOT EXISTS (SELECT 1 FROM public.book_pushed_covers pc
                        WHERE pc.owner_id = bc.owner_id AND pc.book_id = bc.book_id);
    IF uncovered <> 0 THEN
        RAISE EXCEPTION 'migration 127: % never-pushed Books selected an available Catalog cover with no per-Book row', uncovered;
    END IF;
END
$$;

-- Stop reading the tables below before they drop. The same columns are kept so
-- my_books_evidence needs no rebuild; the Catalog-entry branches go with the
-- entries this migration removes.
CREATE OR REPLACE VIEW public.book_cover_states AS
 SELECT b.owner_id,
    b.id AS book_id,
    CASE WHEN pc.book_id IS NOT NULL THEN 'available'::text ELSE 'none'::text END AS state,
    CASE WHEN pc.book_id IS NOT NULL THEN pc.width ELSE 0 END AS width,
    CASE WHEN pc.book_id IS NOT NULL THEN pc.height ELSE 0 END AS height
   FROM public.books b
     LEFT JOIN public.book_pushed_covers pc ON pc.owner_id = b.owner_id AND pc.book_id = b.id;

DROP TABLE public.book_covers;
DROP TABLE public.catalog_entry_covers;

ALTER TABLE public.book_pushed_covers RENAME TO book_covers;
ALTER TABLE public.book_covers RENAME CONSTRAINT book_pushed_covers_pkey TO book_covers_pkey;
ALTER TABLE public.book_covers RENAME CONSTRAINT book_pushed_covers_book_fkey TO book_covers_book_fkey;
ALTER TABLE public.book_covers RENAME CONSTRAINT book_pushed_covers_data_check TO book_covers_data_check;

-- Name the renamed table in the stored definition.
CREATE OR REPLACE VIEW public.book_cover_states AS
 SELECT b.owner_id,
    b.id AS book_id,
    CASE WHEN pc.book_id IS NOT NULL THEN 'available'::text ELSE 'none'::text END AS state,
    CASE WHEN pc.book_id IS NOT NULL THEN pc.width ELSE 0 END AS width,
    CASE WHEN pc.book_id IS NOT NULL THEN pc.height ELSE 0 END AS height
   FROM public.books b
     LEFT JOIN public.book_covers pc ON pc.owner_id = b.owner_id AND pc.book_id = b.id;

DO $$
DECLARE
    remaining bigint;
    covers bigint;
BEGIN
    SELECT count(*) INTO remaining
      FROM pg_class c
      JOIN pg_namespace n ON n.oid = c.relnamespace
     WHERE n.nspname = 'public'
       AND c.relname IN ('book_pushed_covers', 'catalog_entry_covers');
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 127: % retired cover tables remain', remaining;
    END IF;
    SELECT count(*) INTO remaining
      FROM information_schema.columns
     WHERE table_schema = 'public' AND table_name = 'book_covers'
       AND column_name IN ('media_type', 'content_hash', 'bytes');
    IF remaining <> 3 THEN
        RAISE EXCEPTION 'migration 127: book_covers is not in the pushed shape';
    END IF;
    SELECT count(*) INTO remaining
      FROM information_schema.columns
     WHERE table_schema = 'public' AND table_name = 'book_covers'
       AND column_name = 'selected_connection_id';
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 127: the book_covers selection pointer still exists';
    END IF;
    SELECT count(*) INTO remaining
      FROM pg_constraint
     WHERE conname IN ('book_covers_pkey', 'book_covers_book_fkey', 'book_covers_data_check');
    IF remaining <> 3 THEN
        RAISE EXCEPTION 'migration 127: % renamed book_covers constraints are missing', 3 - remaining;
    END IF;
    SELECT count(*) INTO covers FROM public.book_covers;
    RAISE NOTICE 'migration 127: Catalog-entry cover selection retired; % Books keep a cover', covers;
END
$$;

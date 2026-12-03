-- Drop the retired OPDS catalog structure (spec #3020, ticket #3163; ADR 0147
-- decision 6). Catalog connections are retired, their data was deleted by
-- 000111, and the alias and preparation-failure identities that named them are
-- gone (000125, 000126). Structural only: no row is otherwise rewritten.
--
-- Guard: the three tables are dropped, so the migration refuses to run while
-- any row remains in opds_connections, catalogue_entries or
-- catalogue_sync_status. 000111 deleted every row; a row that survives names a
-- catalog nobody reads, and there is no application path left to preserve it
-- against. Raise before any DDL so the whole transaction rolls back.
--
-- What it does, in one transaction: drops catalogue_sync_status, then
-- catalogue_entries, then opds_connections. DROP TABLE removes each table's
-- primary key, checks, foreign keys, indexes and comment with it. Nothing
-- references the three tables by this point: 000125 dropped
-- book_aliases.connection_id and its foreign key, and 000126 dropped
-- book_preparation_failures.connection_id and its foreign key. No view reads
-- any of them, so no dependent view needs replacing. Finally it verifies the
-- tables are gone and raises, rolling everything back, if one remains.
--
-- Compatibility boundary (ADR 0038): stop every old server and worker before
-- the new binary's startup runs this migration, and never restart an old
-- binary against the migrated schema. An old binary reads and writes
-- opds_connections, catalogue_entries and catalogue_sync_status, all dropped
-- here.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: three DROP TABLE statements take ACCESS EXCLUSIVE locks on the three
-- empty tables for the length of this transaction. It rewrites no other table.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once; the guard is read-only. It is not restartable in place after a
-- partial run; the migration runs as one transaction, so a failure leaves the
-- schema unchanged apart from golang-migrate's dirty version. Fix the reported
-- cause and `migrate force 127` (the migration before 128), then migrate up
-- again.
--
-- Failure detection: the guard raises with the surviving row count of the
-- first non-empty table; the final check raises if a table is still present.
-- Any other error aborts the whole transaction.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070); the
-- down migration recreates the three tables, their constraints, indexes and
-- column comments empty. It restores no data, and none is lost here: no row
-- may exist for this migration to run. A production rollback restores the
-- pre-migration backup instead.
DO $$
DECLARE
    remaining bigint;
BEGIN
    SELECT count(*) INTO remaining FROM public.catalogue_entries;
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 128: % Catalog index entries remain', remaining;
    END IF;
    SELECT count(*) INTO remaining FROM public.catalogue_sync_status;
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 128: % sync statuses remain', remaining;
    END IF;
    SELECT count(*) INTO remaining FROM public.opds_connections;
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 128: % OPDS connections remain', remaining;
    END IF;
END
$$;

DROP TABLE public.catalogue_sync_status;
DROP TABLE public.catalogue_entries;
DROP TABLE public.opds_connections;

DO $$
DECLARE
    remaining bigint;
BEGIN
    SELECT count(*) INTO remaining
      FROM pg_class c
      JOIN pg_namespace n ON n.oid = c.relnamespace
     WHERE n.nspname = 'public'
       AND c.relname IN ('opds_connections', 'catalogue_entries', 'catalogue_sync_status');
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 128: % retired catalog tables remain', remaining;
    END IF;
    RAISE NOTICE 'migration 128: OPDS connection, Catalog index and sync status tables dropped';
END
$$;

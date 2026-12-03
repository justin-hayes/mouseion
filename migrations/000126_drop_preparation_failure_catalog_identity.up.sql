-- Remove the retired Catalog connection and entry identity from Book
-- preparation failures (ADR 0147 decision 6, spec #3020, ticket #3161).
-- STRUCTURAL: the two nullable columns, the two checks that pair and validate
-- them, and the connection foreign key go; no row is otherwise rewritten.
--
-- An EPUB acquisition failure is now stage + code only. The stage and code
-- vocabulary is unchanged, including the entry stage's catalog_entry_missing
-- code that tells the learner to push the Book from Calibre. Migration 000111
-- already converted or deleted every failure that named a connection, so the
-- guard below should find none; if one remains it raises and the whole
-- migration rolls back, because dropping the columns would silently discard
-- that identity.
--
-- The provenance check keeps its rule minus the removed columns: a Classical
-- row carries reading_unit_key and definition_revision; every other row has
-- both NULL and a stage of entry, fetch, source or import. The revision, stage,
-- code, unit-key, owner/Book and unit-key checks are untouched.
--
-- Compatibility boundary (ADR 0038): stop every old server and worker before
-- the new binary's startup runs this migration, and never restart an old
-- binary against the migrated schema. An old binary writes
-- book_preparation_failures.connection_id and entry_identifier, both dropped
-- here.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one catalog-only ALTER TABLE dropping two nullable columns and three
-- constraints and re-adding one check. It rewrites no rows and holds ACCESS
-- EXCLUSIVE on book_preparation_failures for the statement.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once; the guard is read-only. A failed run leaves the version dirty and
-- refuses to start until it is cleared: fix the cause, force the version back
-- to the previous migration (`migrate force <version>`), and restart so this
-- migration runs again.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration recreates the two nullable columns, their checks and the
-- connection foreign key empty; it cannot restore an identity the up migration
-- discards, so recovery is only from a database backup taken before the
-- release.
DO $$
DECLARE
    named_failures bigint;
BEGIN
    SELECT count(*) INTO named_failures
      FROM public.book_preparation_failures
     WHERE connection_id IS NOT NULL OR entry_identifier IS NOT NULL;
    IF named_failures <> 0 THEN
        RAISE EXCEPTION 'migration 126: % Book preparation failures still name a connection or Catalog entry', named_failures;
    END IF;
END
$$;

ALTER TABLE public.book_preparation_failures
    DROP CONSTRAINT book_preparation_failures_entry_pair_check,
    DROP CONSTRAINT book_preparation_failures_entry_identifier_check,
    DROP CONSTRAINT book_preparation_failures_provenance_check,
    DROP CONSTRAINT book_preparation_failures_owner_connection_fkey,
    DROP COLUMN connection_id,
    DROP COLUMN entry_identifier,
    ADD CONSTRAINT book_preparation_failures_provenance_check
        CHECK (((reading_unit_key IS NOT NULL) AND (definition_revision IS NOT NULL))
            OR ((reading_unit_key IS NULL) AND (definition_revision IS NULL)
                AND (stage = ANY (ARRAY['entry'::text, 'fetch'::text, 'source'::text, 'import'::text]))));

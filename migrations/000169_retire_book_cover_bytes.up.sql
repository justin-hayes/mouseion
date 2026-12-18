-- Book covers are stored only in the shared S3-compatible object store
-- (ADR 0199 §1, §9; spec #4199; ticket #4218). One successor structural
-- migration: it refuses while any cover row has no object reference, makes
-- book_covers.bytes_object_key NOT NULL and drops the legacy inline bytea
-- column with its non-empty check. Migration 000127 retired the old
-- Catalog-entry cover tables and renamed book_pushed_covers to book_covers, so
-- book_covers is the only cover table; no row is rewritten and no data moves.
--
-- bytes_object_key holds the full object key in the shared bucket:
-- covers/<lowercase hex SHA-256 of the image bytes>. Migration 000166 added it
-- nullable while the startup backfill copied each row's inline bytes into the
-- bucket; the covers portion of that backfill is removed with this migration.
-- The data check keeps the media type, dimensions and content hash rules and
-- drops the old inline-bytes requirement; the key check keeps the format rule
-- without the now-impossible NULL branch.
--
-- Compatibility boundary (ADR 0038): stop every old server and worker before
-- the new binary's startup runs this migration, and never restart an old
-- binary against the migrated schema. The previous application version reads
-- book_covers.bytes and treats bytes_object_key as optional; this migration
-- drops bytes and requires a reference, so the old version cannot read or
-- write covers on the migrated schema.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one guard query followed by DROP CONSTRAINT, ALTER COLUMN SET NOT
-- NULL, DROP COLUMN and two CHECK constraint definitions on
-- public.book_covers. The lock is ACCESS EXCLUSIVE on that table for the short
-- DDL; it rewrites no rows.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once; the guard is read-only. It runs as one transaction; a failure
-- leaves the schema unchanged apart from golang-migrate's dirty version. To
-- tell an unapplied 169 from a failed 169, read schema_migrations: version 168
-- with dirty = false means 169 never ran, so restart; version 169 with
-- dirty = true means the failed run applied nothing, so fix the reported
-- cause, `migrate force 168` (the migration before 169), and restart so 169
-- runs again. The statements are plain, not IF EXISTS, relying on
-- golang-migrate applying the version once.
--
-- Guard recovery: migration 168 refuses while any cover lacks a reference, so
-- this guard fires only if a reference was cleared after 168 committed. Do not
-- start the previous release then: 168 dropped the source bytea columns its
-- startup backfill reads. Either set every missing reference by hand (upload
-- the cover's bytes to covers/<sha256 of the bytes> and set bytes_object_key)
-- or restore the database backup taken before the upgrade, then retry as
-- above.
--
-- Failure detection: the guard raises naming book_covers and the number of
-- rows with no bytes_object_key, and rolls the whole migration back; after it,
-- information_schema still reports bytes nullable, bytes_object_key nullable,
-- and both 000166 checks. Any malformed statement also aborts the migration.
-- After success, information_schema reports bytes absent, bytes_object_key NOT
-- NULL, book_covers_bytes_object_key_check matching only covers/<sha256>, and
-- book_covers_data_check without a bytes clause.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration restores nullable bytes and bytes_object_key columns and the
-- 000166 checks as a development convenience only; it cannot restore the
-- dropped inline image bytes. Recovery to the previous release therefore
-- requires the database backup taken before the upgrade; objects already in
-- the bucket are left untouched. Take a database backup before upgrading.
--
-- Structural DDL only.
DO $$
DECLARE
    missing_references bigint;
BEGIN
    SELECT count(*) INTO missing_references
      FROM public.book_covers
     WHERE bytes_object_key IS NULL;
    IF missing_references <> 0 THEN
        RAISE EXCEPTION 'migration 169: book_covers has % row(s) with no bytes_object_key; migration 168 has already dropped the source bytea columns, so the previous release cannot run against this schema: upload each cover''s bytes to covers/<sha256> and set its bytes_object_key, or restore the database backup taken before the upgrade, then retry', missing_references;
    END IF;
END
$$;

ALTER TABLE public.book_covers DROP CONSTRAINT book_covers_data_check;

ALTER TABLE public.book_covers DROP CONSTRAINT book_covers_bytes_object_key_check;

ALTER TABLE public.book_covers ALTER COLUMN bytes_object_key SET NOT NULL;

ALTER TABLE public.book_covers DROP COLUMN bytes;

ALTER TABLE public.book_covers ADD CONSTRAINT book_covers_bytes_object_key_check
    CHECK (bytes_object_key ~ '^covers/[0-9a-f]{64}$');

ALTER TABLE public.book_covers ADD CONSTRAINT book_covers_data_check CHECK (
    btrim(media_type) <> ''::text
    AND width > 0
    AND height > 0
    AND btrim(content_hash) <> ''::text
);

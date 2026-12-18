-- Book covers move into the S3-compatible object store (ADR 0199 §1, §4, §5,
-- §9; spec #4198; ticket #4214). One additive structural migration: it adds a
-- reference column to the one cover table, book_covers, makes the stored
-- bytea nullable and relaxes the data check so a row may hold either the
-- bytes or an object reference. Migration 127 retired the old Catalog-entry
-- cover tables and renamed book_pushed_covers to book_covers, so there is only
-- this one cover table. No row is rewritten and no data moves here; the
-- startup backfill copies existing bytes into the bucket and sets the
-- reference separately (ADR 0038).
--
-- bytes_object_key holds the full object key in the shared bucket:
-- covers/<lowercase hex SHA-256 of the image bytes>. It is NULL for rows not
-- yet copied by the backfill, when bytes still holds the image. The relaxed
-- check keeps the media type, dimensions and content hash requirements and
-- accepts a row with non-empty bytes, with a non-blank reference, or both
-- (the backfill leaves bytes in place after setting the reference).
--
-- Compatibility boundary: the previous application version ignores
-- bytes_object_key and reads bytes. Stop the previous version before this
-- migration and do not run old and new versions against the same database.
-- Old rows keep their bytes, so a no-data-step rollback is safe only before
-- the first new write after the upgrade; after that restore the pre-migration
-- database backup. New writes clear bytes on a replaced cover, and new Library
-- files exist only in the bucket while the Library file volume is read-only,
-- so the previous version cannot read them.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one ALTER TABLE ADD COLUMN, one ALTER COLUMN DROP NOT NULL, one new
-- key-format CHECK constraint and one CHECK constraint replacement on
-- public.book_covers. The lock is ACCESS EXCLUSIVE on that table for the short
-- DDL; it rewrites no rows.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. To tell an unapplied 166 from a
-- failed 166, read schema_migrations: version 165 with dirty = false means 166
-- never ran, so restart; version 166 with dirty = true means the failed run
-- applied nothing, so fix the reported cause, `migrate force 165` (the
-- migration before 166), and restart so 166 runs again. The statements are
-- plain, not IF EXISTS, relying on golang-migrate applying the version once.
--
-- Failure detection: a malformed statement aborts the migration. After it,
-- information_schema reports bytes_object_key, bytes nullable,
-- book_covers_bytes_object_key_check and the relaxed book_covers_data_check,
-- and every row still has its bytes.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration restores the old shape as a development convenience only: it
-- fails once any cover row holds a reference without bytes (a pushed cover
-- written by this release), because restoring NOT NULL cannot invent the
-- bytes. A production rollback that must also run the old version restores
-- the pre-migration database backup; the copied objects stay in the bucket.
--
-- Structural DDL only.
ALTER TABLE public.book_covers ADD COLUMN bytes_object_key text;

ALTER TABLE public.book_covers ALTER COLUMN bytes DROP NOT NULL;

ALTER TABLE public.book_covers DROP CONSTRAINT book_covers_data_check;

ALTER TABLE public.book_covers ADD CONSTRAINT book_covers_bytes_object_key_check
    CHECK (bytes_object_key IS NULL OR bytes_object_key ~ '^covers/[0-9a-f]{64}$');

ALTER TABLE public.book_covers ADD CONSTRAINT book_covers_data_check CHECK (
    ((bytes IS NOT NULL AND octet_length(bytes) > 0)
        OR (bytes_object_key IS NOT NULL AND btrim(bytes_object_key) <> ''::text))
    AND (bytes_object_key IS NULL OR btrim(bytes_object_key) <> ''::text)
    AND btrim(media_type) <> ''::text
    AND width > 0
    AND height > 0
    AND btrim(content_hash) <> ''::text
);

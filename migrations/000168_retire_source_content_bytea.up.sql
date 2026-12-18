-- Retire the inline bytea copy of source content (ADR 0199 §9; ticket #4217).
-- STRUCTURAL: source materials and content revisions must reference their
-- object bytes before both bytea content columns and the checks and triggers
-- that name them go; no row is otherwise rewritten or deleted.
--
-- Guard: 000165 and 000166 added the nullable content_object_key and
-- bytes_object_key columns, and the previous release's startup backfill copied
-- every existing row's bytea into the bucket and set its reference. This
-- migration refuses to run while any source material or content revision row
-- has no content_object_key, or any book_covers row has no bytes_object_key,
-- raising before any DDL with each of the three tables and its missing row
-- count so the whole transaction rolls back. Dropping content while a row had
-- no reference would silently discard those bytes. Covers are checked here,
-- not only in 000169, so a cover row without a reference stops the upgrade
-- before any source column is dropped, while the previous release can still
-- run against the schema: start it once to complete the backfill, verify it,
-- then upgrade.
--
-- What it does, in this order, in one transaction:
--   1. Drops source_materials_content_present_check and
--      source_materials.content, and makes source_materials.content_object_key
--      NOT NULL.
--   2. Drops source_content_revisions_content_present_check and the 000165
--      relaxed source_content_revisions_check, drops
--      source_content_revisions.content, makes
--      source_content_revisions.content_object_key NOT NULL, and re-adds
--      source_content_revisions_check as digest_version = 0 or
--      content_digest = 'sha256:' || substring(content_object_key FROM 9). The
--      content_object_key format checks remain.
--   3. Replaces reject_source_material_content_replacement() without the
--      dropped content comparison: it keeps its full_text and content_hash
--      guard and also rejects any change to content_object_key. Replaces
--      reject_source_content_revision_change() without the dropped content
--      comparison: it still allows only filling an empty document_digest and
--      now requires content_object_key unchanged (the column is NOT NULL, so
--      000165's allowance for filling an empty key is gone). Both triggers
--      guard immutability; neither reads the object.
--
-- Compatibility boundary (ADR 0038): stop every old server and worker before
-- the new binary's startup runs this migration, and never restart an old
-- binary against the migrated schema. An old binary reads and writes
-- source_materials.content and source_content_revisions.content, both dropped
-- here, so it cannot run against this schema even with no data step.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one catalog-only ALTER TABLE on each of source_materials and
-- source_content_revisions. Each scans the small existing tables (production
-- holds a few source rows and revisions together under 10 MB) to validate SET
-- NOT NULL and drops a column, and holds ACCESS EXCLUSIVE on that table for the
-- statement.
-- The new digest check validates existing rows; replacing the two trigger
-- functions is immediate without rewriting rows. No data is moved or deleted
-- beyond the dropped bytea columns. The migration runs in one transaction.
--
-- Idempotency and retry: golang-migrate records the version, so the DDL runs
-- once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. A failed 168 is marked dirty at
-- 168; fix the reported cause (for the guard, run the previous release's
-- backfill or set the missing references), `migrate force 167` (the migration
-- before 168), then restart so 168 runs again. A failed 168 applied nothing,
-- so the previous release can still run against the schema to finish its
-- backfill.
--
-- Failure detection: the guard raises with each table's count of rows missing
-- an object reference; a malformed statement aborts the transaction.
-- After success information_schema.columns lists content_object_key as NOT NULL
-- and no content column on either source table, and the triggers reject
-- updates without naming the dropped column.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070).
-- This migration cannot be rolled back by its down migration because the
-- inline bytea bytes are dropped; restore the pre-migration database backup
-- taken before the upgrade instead. The down migration is a development
-- convenience only: it restores the nullable 000167 columns, checks and
-- triggers, leaving content NULL and preserving the object references, and it
-- never recovers the dropped bytes or deletes bucket objects.
--
-- Structural DDL only.
DO $$
DECLARE
    missing_materials bigint;
    missing_revisions bigint;
    missing_covers bigint;
BEGIN
    SELECT count(*) INTO missing_materials
      FROM public.source_materials
     WHERE content_object_key IS NULL;
    SELECT count(*) INTO missing_revisions
      FROM public.source_content_revisions
     WHERE content_object_key IS NULL;
    SELECT count(*) INTO missing_covers
      FROM public.book_covers
     WHERE bytes_object_key IS NULL;
    IF missing_materials <> 0 OR missing_revisions <> 0 OR missing_covers <> 0 THEN
        RAISE EXCEPTION 'migration 168: rows with no object reference: source_materials.content_object_key % row(s), source_content_revisions.content_object_key % row(s), book_covers.bytes_object_key % row(s); every source material, content revision and book cover must reference its object before the bytea columns are dropped: start the previous release once so its startup backfill sets the references, verify it, then upgrade', missing_materials, missing_revisions, missing_covers;
    END IF;
END
$$;

ALTER TABLE public.source_materials
    DROP CONSTRAINT source_materials_content_present_check,
    ALTER COLUMN content_object_key SET NOT NULL,
    DROP COLUMN content;

ALTER TABLE public.source_content_revisions
    DROP CONSTRAINT source_content_revisions_content_present_check,
    DROP CONSTRAINT source_content_revisions_check,
    ALTER COLUMN content_object_key SET NOT NULL,
    DROP COLUMN content,
    ADD CONSTRAINT source_content_revisions_check CHECK (
        digest_version = 0
        OR content_digest = 'sha256:'::text || substring(content_object_key FROM 9)
    );

-- Source materials remain content-immutable through full_text, content_hash
-- and the object reference that now holds the bytes; the dropped content column
-- is no longer compared.
CREATE OR REPLACE FUNCTION public.reject_source_material_content_replacement() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF OLD.full_text IS DISTINCT FROM NEW.full_text
    OR OLD.content_hash IS DISTINCT FROM NEW.content_hash
    OR OLD.content_object_key IS DISTINCT FROM NEW.content_object_key THEN
  RAISE EXCEPTION 'source content is immutable; create a new content revision';
 END IF;
 RETURN NEW;
END;
$$;

-- Revisions remain immutable: the trigger still rejects any change except
-- filling an empty document_digest (from 000084), without comparing the
-- dropped content column. content_object_key is NOT NULL, so it must stay
-- unchanged.
CREATE OR REPLACE FUNCTION public.reject_source_content_revision_change() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF TG_OP = 'UPDATE'
    AND NEW.revision_id = OLD.revision_id
    AND NEW.owner_id = OLD.owner_id
    AND NEW.source_material_id = OLD.source_material_id
    AND NEW.digest_version = OLD.digest_version
    AND NEW.content_digest = OLD.content_digest
    AND NEW.full_text = OLD.full_text
    AND NEW.created_at = OLD.created_at
    AND (NEW.document_digest IS NOT DISTINCT FROM OLD.document_digest
         OR (OLD.document_digest IS NULL AND NEW.document_digest IS NOT NULL))
    AND NEW.content_object_key = OLD.content_object_key THEN
  RETURN NEW;
 END IF;
 RAISE EXCEPTION 'source content revisions are immutable';
END;
$$;

-- Retire the inline bytea copy of source content (ADR 0199 §9; ticket #4217).
-- STRUCTURAL: source materials and content revisions must reference their
-- object bytes before both bytea content columns and the checks and triggers
-- that name them go; no row is otherwise rewritten or deleted.
--
-- Guard: 000165 made both content_object_key columns nullable and the previous
-- release's startup backfill copied every existing row's bytea into the bucket
-- and set its reference. This migration refuses to run while any source
-- material or content revision row still has no content_object_key, raising
-- with the table name and missing row count before any DDL so the whole
-- transaction rolls back. Dropping content while a row had no reference would
-- silently discard those bytes; the previous release must be started once to
-- complete the backfill before this migration runs.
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
--      dropped content comparison, keeping its full_text and content_hash
--      guard, and reject_source_content_revision_change() without the dropped
--      content comparison, keeping its document_digest and content_object_key
--      immutability guard. Both triggers stay valid without the dropped column.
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
-- before 168), then restart so 168 runs again.
--
-- Failure detection: the guard raises with the table name and count of rows
-- missing content_object_key; a malformed statement aborts the transaction.
-- After success information_schema.columns lists content_object_key as NOT NULL
-- and no content column on either table, and the triggers reject updates
-- without naming the dropped column.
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
BEGIN
    SELECT count(*) INTO missing_materials
      FROM public.source_materials
     WHERE content_object_key IS NULL;
    IF missing_materials <> 0 THEN
        RAISE EXCEPTION 'migration 168: % source_materials rows have no content_object_key; every source material must reference its object before the content bytea column is dropped', missing_materials;
    END IF;
    SELECT count(*) INTO missing_revisions
      FROM public.source_content_revisions
     WHERE content_object_key IS NULL;
    IF missing_revisions <> 0 THEN
        RAISE EXCEPTION 'migration 168: % source_content_revisions rows have no content_object_key; every content revision must reference its object before the content bytea column is dropped', missing_revisions;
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

-- Source materials remain content-immutable through full_text and content_hash;
-- the dropped content column is no longer compared.
CREATE OR REPLACE FUNCTION public.reject_source_material_content_replacement() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF OLD.full_text IS DISTINCT FROM NEW.full_text
    OR OLD.content_hash IS DISTINCT FROM NEW.content_hash THEN
  RAISE EXCEPTION 'source content is immutable; create a new content revision';
 END IF;
 RETURN NEW;
END;
$$;

-- Revisions remain immutable: the trigger still rejects any change except
-- filling an empty document_digest (from 000084) or an empty
-- content_object_key, without comparing the dropped content column.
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
    AND (NEW.content_object_key IS NOT DISTINCT FROM OLD.content_object_key
         OR (OLD.content_object_key IS NULL AND NEW.content_object_key IS NOT NULL)) THEN
  RETURN NEW;
 END IF;
 RAISE EXCEPTION 'source content revisions are immutable';
END;
$$;

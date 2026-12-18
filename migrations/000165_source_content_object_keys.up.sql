-- Source bytes move to object storage (ADR 0199 §4, §9; ticket #4213).
--
-- Additive structural DDL only. source_materials and source_content_revisions
-- gain content_object_key, the bucket key ('sources/<sha256>') of the bytes
-- that content holds, and their content bytea columns become nullable so a row
-- can record the reference without duplicating the bytes. The baseline digest
-- check on source_content_revisions is relaxed so a digest_version = 1 row may
-- hold bytes or a reference (or both after the startup backfill), while
-- content_digest still means the SHA-256 of the content wherever it lives;
-- digest_version = 0 keeps its legacy escape. No row is copied or rewritten:
-- the startup backfill (persistence.BackfillObjects, run by cmd/server before
-- serving) copies every existing bytea into the bucket and sets
-- content_object_key, leaving content untouched (ADR 0038 §9, ADR 0199 §9).
--
-- The revision immutability trigger from 000084 is replaced so it still checks
-- the same columns with NULL-safe comparisons and permits filling an empty
-- content_object_key exactly once, as the backfill does. The same function
-- already permitted filling an empty document_digest; source_materials keeps
-- its content-content trigger, which does not guard the new column.
--
-- Owner: release operator, through the normal startup migration pass.
-- Impact: ADD COLUMN and DROP NOT NULL take a brief ACCESS EXCLUSIVE lock on
-- source_materials and source_content_revisions; adding the check constraints
-- validates the small existing tables (production holds a few source rows and
-- revisions together under 10 MB), and replacing the trigger function is
-- immediate without rewriting rows. No data is moved or deleted. The migration
-- runs in one transaction. Stop the previous release before this migration and
-- do not run old and new versions against the same database: existing bytea
-- rows stay readable by the previous release while the new version backfills
-- them, but after the first new write a row holds only a reference the
-- previous release cannot read and new Library files exist only in the bucket
-- while the Library file volume is read-only. A no-data-step rollback is safe
-- only before that first new write; afterwards restore the pre-migration
-- database backup.
--
-- Idempotency and retry: golang-migrate records the version, so the DDL runs
-- once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. A failed 165 is marked dirty at
-- 165; fix the reported cause and `migrate force 164` (the migration before
-- 165), then restart so 165 runs again.
--
-- Failure detection: a malformed statement aborts the transaction; after
-- success information_schema.columns lists content_object_key on both tables
-- and source_materials.content is nullable. A wrong-but-valid shape surfaces
-- as startup query errors naming the added columns.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070).
-- The bytea content stays in place, so before the first new write after the
-- upgrade the previous release can run against this schema with no data step.
-- After that first write a row holds only a reference (and new Library files
-- live only in the bucket), so a rollback restores the pre-migration database
-- backup instead. The down migration is a development convenience only: it
-- restores the original NOT NULL columns and digest check and drops the
-- reference columns, which fails on any row that holds a reference without
-- bytea; no data is recovered, because objects remain in the bucket.
ALTER TABLE public.source_materials
    ADD COLUMN content_object_key text,
    ALTER COLUMN content DROP NOT NULL,
    ADD CONSTRAINT source_materials_content_object_key_check
        CHECK (content_object_key IS NULL OR content_object_key ~ '^sources/[0-9a-f]{64}$'),
    ADD CONSTRAINT source_materials_content_present_check
        CHECK (content IS NOT NULL OR content_object_key IS NOT NULL);

ALTER TABLE public.source_content_revisions
    DROP CONSTRAINT source_content_revisions_check,
    ADD COLUMN content_object_key text,
    ALTER COLUMN content DROP NOT NULL,
    ADD CONSTRAINT source_content_revisions_content_object_key_check
        CHECK (content_object_key IS NULL OR content_object_key ~ '^sources/[0-9a-f]{64}$'),
    ADD CONSTRAINT source_content_revisions_content_present_check
        CHECK (content IS NOT NULL OR content_object_key IS NOT NULL),
    ADD CONSTRAINT source_content_revisions_check CHECK (
        digest_version = 0
        OR (
            content IS NOT NULL
            AND content_digest = 'sha256:'::text || encode(public.digest(content, 'sha256'::text), 'hex'::text)
            AND (
                content_object_key IS NULL
                OR content_object_key = 'sources/'::text || encode(public.digest(content, 'sha256'::text), 'hex'::text)
            )
        )
        OR (
            content IS NULL
            AND content_object_key IS NOT NULL
            AND content_digest = 'sha256:'::text || substring(content_object_key FROM 9)
        )
    );

-- Revisions remain immutable: the trigger still rejects any change except
-- filling an empty document_digest (from 000084) or an empty
-- content_object_key (backfill). The content columns may now be NULL, so their
-- comparison uses IS NOT DISTINCT FROM.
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
    AND NEW.content IS NOT DISTINCT FROM OLD.content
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

-- Development convenience only (ADR 0038, ADR 0070; ticket #4213). Restores
-- the 000164 shape: drops the object-key columns and the relaxed digest
-- check, and makes both content bytea columns NOT NULL again. It fails on any
-- row that already holds only a reference (no bytea content), and it never
-- restores or deletes bucket objects; their bytes stay in the bucket.
--
-- Forward-only in production (ADR 0038, ADR 0070). Running the previous
-- release against the same database with no data step is safe only before the
-- first new write after the upgrade; after that restore the pre-migration
-- database backup instead, never relying on this down migration.
CREATE OR REPLACE FUNCTION public.reject_source_content_revision_change() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF TG_OP = 'UPDATE'
    AND OLD.document_digest IS NULL
    AND NEW.document_digest IS NOT NULL
    AND NEW.revision_id = OLD.revision_id
    AND NEW.owner_id = OLD.owner_id
    AND NEW.source_material_id = OLD.source_material_id
    AND NEW.digest_version = OLD.digest_version
    AND NEW.content_digest = OLD.content_digest
    AND NEW.content = OLD.content
    AND NEW.full_text = OLD.full_text
    AND NEW.created_at = OLD.created_at THEN
  RETURN NEW;
 END IF;
 RAISE EXCEPTION 'source content revisions are immutable';
END;
$$;

ALTER TABLE public.source_content_revisions
    DROP CONSTRAINT source_content_revisions_content_present_check,
    DROP CONSTRAINT source_content_revisions_content_object_key_check,
    DROP CONSTRAINT source_content_revisions_check;

ALTER TABLE public.source_content_revisions
    ALTER COLUMN content SET NOT NULL,
    DROP COLUMN content_object_key,
    ADD CONSTRAINT source_content_revisions_check
        CHECK (digest_version = 0 OR content_digest = 'sha256:'::text || encode(public.digest(content, 'sha256'::text), 'hex'::text));

ALTER TABLE public.source_materials
    DROP CONSTRAINT source_materials_content_present_check,
    DROP CONSTRAINT source_materials_content_object_key_check,
    ALTER COLUMN content SET NOT NULL,
    DROP COLUMN content_object_key;

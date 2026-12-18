-- Development convenience only (ADR 0038, ADR 0070; ticket #4217). Restores
-- the 000167 shape: makes both content_object_key columns nullable again, adds
-- both content bytea columns nullable, restores the content-presence checks and
-- the 000165 relaxed digest check, and restores the 000165/000001 trigger
-- functions that compare content. The dropped bytea bytes are not recovered:
-- every restored content column stays NULL and the object references are
-- preserved. Bucket objects are neither restored nor deleted by this script.
--
-- Forward-only in production (ADR 0038, ADR 0070). This release cannot be
-- rolled back by a down migration because the inline source bytes are dropped;
-- restore the pre-migration database backup instead, never relying on this
-- down migration.
CREATE OR REPLACE FUNCTION public.reject_source_material_content_replacement() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF OLD.content IS DISTINCT FROM NEW.content
    OR OLD.full_text IS DISTINCT FROM NEW.full_text
    OR OLD.content_hash IS DISTINCT FROM NEW.content_hash THEN
  RAISE EXCEPTION 'source content is immutable; create a new content revision';
 END IF;
 RETURN NEW;
END;
$$;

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

ALTER TABLE public.source_content_revisions
    DROP CONSTRAINT source_content_revisions_check,
    ALTER COLUMN content_object_key DROP NOT NULL,
    ADD COLUMN content bytea,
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

ALTER TABLE public.source_materials
    ALTER COLUMN content_object_key DROP NOT NULL,
    ADD COLUMN content bytea,
    ADD CONSTRAINT source_materials_content_present_check
        CHECK (content IS NOT NULL OR content_object_key IS NOT NULL);

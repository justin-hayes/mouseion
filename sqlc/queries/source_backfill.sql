-- Startup backfill of source bytes into object storage (ADR 0199 §9). Each
-- row without a reference is listed with the bytea content it still holds; the
-- persistence backfill puts the object and sets the key in a per-row
-- transaction, leaving content untouched.

-- name: ListSourceMaterialsMissingContentObjectKey :many
SELECT id::text, owner_id::text, content
FROM source_materials
WHERE content_object_key IS NULL AND content IS NOT NULL
ORDER BY owner_id, id;

-- name: ListSourceContentRevisionsMissingContentObjectKey :many
SELECT revision_id::text, owner_id::text, content
FROM source_content_revisions
WHERE content_object_key IS NULL AND content IS NOT NULL
ORDER BY owner_id, revision_id;

-- name: SetSourceMaterialContentObjectKey :execrows
UPDATE source_materials
SET content_object_key = $3
WHERE owner_id = $1 AND id = $2 AND content_object_key IS NULL;

-- name: SetSourceContentRevisionObjectKey :execrows
UPDATE source_content_revisions
SET content_object_key = $3
WHERE owner_id = $1 AND revision_id = $2 AND content_object_key IS NULL;

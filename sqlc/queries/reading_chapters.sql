-- The chapter a Device position points into is derived on the Book detail read
-- only, from the Document digest of the content revision the Book's analysis was
-- built from and that snapshot's units. Nothing here is stored.

-- name: GetContentRevisionDocumentDigest :one
SELECT COALESCE(document_digest, '')::text AS document_digest
FROM source_content_revisions
WHERE owner_id = sqlc.arg('owner') AND revision_id = sqlc.arg('revision');

-- name: ListChapterUnitsForSnapshot :many
SELECT unit_id, unit_order, spine_index, title, title_source
FROM source_material_units
WHERE owner_id = sqlc.arg('owner') AND snapshot_id = sqlc.arg('snapshot')
ORDER BY unit_order;

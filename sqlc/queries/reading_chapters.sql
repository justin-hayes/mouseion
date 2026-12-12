-- The chapter a Device position points into is derived on the Book detail read
-- only, from the Document digests the content revision the Book's analysis was
-- built from accepts and that snapshot's units. Nothing here is stored.

-- name: ListContentRevisionDocumentDigests :many
SELECT document_digest::text AS document_digest
FROM source_content_revision_document_digests
WHERE owner_id = sqlc.arg('owner') AND revision_id = sqlc.arg('revision')
ORDER BY document_digest;

-- name: ListChapterUnitsForSnapshot :many
SELECT unit_id, unit_order, spine_index, title, title_source, manifest_id
FROM source_material_units
WHERE owner_id = sqlc.arg('owner') AND snapshot_id = sqlc.arg('snapshot')
ORDER BY unit_order;

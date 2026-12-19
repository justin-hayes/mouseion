-- Immutable source revisions and extracted EPUB-unit snapshots.

-- name: UpsertSourceMaterialForExtractedUnits :one
INSERT INTO source_materials(owner_id, language, source_identifier, title, media_type, content_hash, content_object_key, full_text)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT(owner_id, source_identifier) DO UPDATE SET
  language = excluded.language,
  title = excluded.title,
  media_type = excluded.media_type
RETURNING id::text, owner_id::text, language, source_identifier, title, media_type,
          content_hash, content_object_key, full_text, created_at;

-- name: GetCurrentContentRevisionForUpdate :one
SELECT (COALESCE(current_content_revision_id::text, ''))::text AS current_revision_id
FROM source_materials
WHERE owner_id = $1 AND id = $2
FOR UPDATE;

-- name: GetCurrentSourceEvidenceForUpdate :one
SELECT (COALESCE(current_content_revision_id::text, ''))::text AS current_revision_id,
       (COALESCE(current_snapshot_id::text, ''))::text AS current_snapshot_id
FROM source_materials
WHERE owner_id = $1 AND id = $2
FOR UPDATE;

-- name: GetSettledBookSourceForUpdate :one
-- The Book's evidence source, locked, with the view's analysis signals. A
-- source that is not the Book's evidence source, or is no longer linked to the
-- Book, matches no row. Reusing the view keeps a join's re-check on the same
-- evidence as the Book detail that chose to compare.
SELECT e.source_id,
       e.source_media_type,
       e.source_content_revision_id,
       e.source_content_snapshot_id,
       e.analysis_status,
       e.analysis_state,
       e.analysis_run_id
FROM source_materials s
JOIN my_books_evidence e ON e.source_id = s.id::text AND e.book_owner_id = s.owner_id::text
WHERE s.owner_id = $1 AND s.id = $2 AND s.book_id = sqlc.arg('book')::uuid
FOR UPDATE OF s;

-- name: GetSourceContentRevisionByDigest :one
SELECT revision_id::text
FROM source_content_revisions
WHERE owner_id = $1 AND source_material_id = $2 AND content_digest = $3;

-- name: InsertSourceContentRevision :one
INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content_object_key, full_text, document_digest)
VALUES ($1, $2, $3, $4, $5, $6, sqlc.narg('document_digest')::text)
RETURNING revision_id::text;

-- name: FillSourceContentRevisionDocumentDigest :exec
UPDATE source_content_revisions
SET document_digest = sqlc.arg('document_digest')::text
WHERE owner_id = $1 AND revision_id = $2 AND document_digest IS NULL;

-- name: InsertContentRevisionDocumentDigest :execrows
-- Adds a Document digest to the revision's set. A digest the revision already
-- holds keeps its row and origin.
INSERT INTO source_content_revision_document_digests (owner_id, revision_id, document_digest, origin)
VALUES ($1, $2, sqlc.arg('document_digest')::text, sqlc.arg('origin')::text)
ON CONFLICT (owner_id, revision_id, document_digest) DO NOTHING;

-- name: SetCurrentContentRevision :exec
UPDATE source_materials
SET current_content_revision_id = $3
WHERE owner_id = $1 AND id = $2;

-- name: InsertSourceMaterialUnitSnapshot :one
INSERT INTO source_material_unit_snapshots(owner_id, source_material_id, content_revision_id, schema_version, structure_convention_set, matched_convention_identity, matched_convention_version)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING snapshot_id::text;

-- name: GetSourceMaterialUnitSnapshotByExtractionIdentity :one
SELECT snapshot_id::text
FROM source_material_unit_snapshots
WHERE owner_id = $1 AND source_material_id = $2 AND content_revision_id = $3
  AND schema_version = $4 AND structure_convention_set = $5;

-- name: SetCurrentSnapshot :exec
UPDATE source_materials
SET current_snapshot_id = $3
WHERE owner_id = $1 AND id = $2;

-- name: InsertSourceMaterialUnit :exec
INSERT INTO source_material_units(owner_id, source_material_id, snapshot_id, unit_id, unit_order, spine_index,
                                  title, title_source, text, start_offset, end_offset, package_path, manifest_id,
                                  source_href, resolved_href, media_type, properties, linear, navigation_labels,
                                  landmark_types, convention_ancillary, selected)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, true);

-- name: GetSourceContentRevisionContent :one
-- The confirmed content revision's object reference, named by the caller. It
-- never implies that the revision is the source's current one.
SELECT content_object_key
FROM source_content_revisions
WHERE owner_id = $1 AND revision_id = $2;

-- name: GetCurrentSourceMaterialContent :one
SELECT (CASE WHEN r.revision_id IS NOT NULL THEN COALESCE(r.content_object_key, '') ELSE COALESCE(s.content_object_key, '') END)::text AS content_object_key,
       COALESCE(r.full_text, s.full_text) AS full_text,
       (CASE WHEN r.digest_version = 1 THEN r.content_digest ELSE s.content_hash END)::text AS content_hash,
       COALESCE(r.content_digest, '') AS content_digest,
       (COALESCE(r.revision_id::text, ''))::text AS content_revision_id,
       COALESCE(r.digest_version, 0) AS digest_version
FROM source_materials s
LEFT JOIN source_content_revisions r ON r.owner_id = s.owner_id
                                    AND r.revision_id = s.current_content_revision_id
WHERE s.owner_id = $1 AND s.id = $2;

-- The snapshot identity resolves through the source, but structure and units
-- always resolve through the exact snapshot ID. Unit IDs may recur across
-- snapshots, so the snapshot is part of every reference.
-- name: GetCurrentExtractedUnitSnapshotIdentity :one
SELECT snap.snapshot_id::text AS snapshot_id, snap.schema_version,
       snap.content_revision_id::text AS content_revision_id,
       COALESCE(snap.structure_convention_set, '')::text AS structure_convention_set,
       COALESCE(snap.matched_convention_identity, '')::text AS matched_convention_identity,
       COALESCE(snap.matched_convention_version, 0) AS matched_convention_version
FROM source_material_unit_snapshots snap
JOIN source_materials s ON s.owner_id = snap.owner_id
                       AND s.id = snap.source_material_id
                       AND s.current_snapshot_id = snap.snapshot_id
WHERE snap.owner_id = $1 AND snap.source_material_id = $2;

-- name: GetExtractedUnitSnapshotIdentity :one
SELECT snapshot_id::text, schema_version, content_revision_id::text,
       COALESCE(structure_convention_set, '')::text AS structure_convention_set,
       COALESCE(matched_convention_identity, '')::text AS matched_convention_identity,
       COALESCE(matched_convention_version, 0) AS matched_convention_version
FROM source_material_unit_snapshots
WHERE owner_id = $1 AND source_material_id = $2 AND snapshot_id = $3;

-- name: ListExtractedUnitsForSnapshot :many
SELECT u.unit_id, u.unit_order, u.spine_index, u.title, u.title_source, u.text,
       u.start_offset, u.end_offset, u.package_path, u.manifest_id, u.source_href,
       u.resolved_href, u.media_type, u.properties, u.linear, u.navigation_labels,
       u.landmark_types, u.convention_ancillary
FROM source_material_units u
WHERE u.owner_id = $1 AND u.source_material_id = $2 AND u.snapshot_id = $3
ORDER BY u.unit_order;

-- name: ListSnapshotSelectedUnitTexts :many
-- The selected (Main text, ADR 0066) unit texts of one exact owner/source-scoped
-- snapshot in unit order. The caller names the snapshot whose convention it
-- read, so a concurrent Source structure adoption never pairs one snapshot's
-- convention with another snapshot's text.
SELECT u.text::text AS text
FROM source_material_units u
WHERE u.owner_id = sqlc.arg('owner')::uuid
  AND u.source_material_id = sqlc.arg('source')::uuid
  AND u.snapshot_id = sqlc.arg('snapshot')::uuid
  AND u.selected
ORDER BY u.unit_order;

-- name: ListSourceMaterialUnitRoleSpans :many
SELECT unit_id, role, start_offset, end_offset
FROM source_material_unit_role_spans
WHERE owner_id = $1 AND source_material_id = $2 AND snapshot_id = $3
ORDER BY unit_id, start_offset, end_offset;

-- name: ListSourceMaterialUnitHeadingResets :many
SELECT unit_id, "offset"
FROM source_material_unit_heading_resets
WHERE owner_id = $1 AND source_material_id = $2 AND snapshot_id = $3
ORDER BY unit_id, "offset";

-- name: InsertSourceMaterialUnitRoleSpan :exec
INSERT INTO source_material_unit_role_spans(
    owner_id, source_material_id, snapshot_id, unit_id, role, start_offset, end_offset
)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: InsertSourceMaterialUnitHeadingReset :exec
INSERT INTO source_material_unit_heading_resets(owner_id, source_material_id, snapshot_id, unit_id, "offset")
VALUES ($1, $2, $3, $4, $5);

-- name: InsertSourceStructureCheck :exec
INSERT INTO source_structure_checks(
    owner_id, source_material_id, content_revision_id, snapshot_id,
    target_contract_version, structure_convention_set, outcome, result_identity
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (
    owner_id, source_material_id, content_revision_id, snapshot_id,
    target_contract_version, structure_convention_set
) DO NOTHING;

-- name: GetSourceStructureCheck :one
SELECT owner_id::text, source_material_id::text, content_revision_id::text,
       snapshot_id::text, target_contract_version, structure_convention_set,
       outcome, result_identity, checked_at
FROM source_structure_checks
WHERE owner_id = $1 AND source_material_id = $2 AND content_revision_id = $3
  AND snapshot_id = $4 AND target_contract_version = $5
  AND structure_convention_set = $6;

-- The bounded startup scan walks current EPUB Book snapshots whose exact
-- (revision, snapshot, target contract, convention set) key has no successful
-- check yet. Imported classical sources and unlinked sources are excluded.
-- name: ListSourceStructureCheckCandidates :many
SELECT source.owner_id::text, source.id::text,
       source.current_content_revision_id::text, source.current_snapshot_id::text
FROM source_materials source
JOIN source_material_unit_snapshots snapshot
  ON snapshot.owner_id = source.owner_id
 AND snapshot.source_material_id = source.id
 AND snapshot.snapshot_id = source.current_snapshot_id
LEFT JOIN source_structure_checks existing_check
  ON existing_check.owner_id = source.owner_id
 AND existing_check.source_material_id = source.id
 AND existing_check.content_revision_id = source.current_content_revision_id
 AND existing_check.snapshot_id = source.current_snapshot_id
 AND existing_check.target_contract_version = sqlc.arg(target_contract_version)
 AND existing_check.structure_convention_set = sqlc.arg(structure_convention_set)
WHERE source.media_type = 'application/epub+zip'
  AND source.book_id IS NOT NULL
  AND source.current_content_revision_id IS NOT NULL
  AND existing_check.owner_id IS NULL
  AND (snapshot.schema_version < sqlc.arg(target_contract_version) OR COALESCE(snapshot.structure_convention_set, '') <> sqlc.arg(structure_convention_set))
  AND source.id > sqlc.arg(after_source_id)::uuid
ORDER BY source.id
LIMIT sqlc.arg(page_size);

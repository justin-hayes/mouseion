-- Source structure updates (ADR 0103). A Book's retained bytes can be
-- re-extracted under a newer contract, and the learner may adopt the checked
-- result. These reads feed the advisory offer list and the confirmation that
-- revalidates the exact checked evidence before it adopts anything.

-- name: SourceStructureUpdateOffers :many
-- The Books whose current evidence has a successful update-available structure
-- check for the target contract and convention set, by source ID. A check is
-- an offer only while the source still holds the revision and snapshot it was
-- checked against, so a stale check is never shown.
SELECT structure_check.source_material_id, structure_check.content_revision_id,
       structure_check.snapshot_id, structure_check.target_contract_version,
       structure_check.structure_convention_set, structure_check.result_identity
FROM source_structure_checks structure_check
JOIN source_materials source
  ON source.owner_id = structure_check.owner_id AND source.id = structure_check.source_material_id
WHERE structure_check.owner_id = sqlc.arg(owner_id)::uuid
  AND structure_check.source_material_id = ANY(sqlc.arg(source_ids)::uuid[])
  AND structure_check.outcome = 'update_available'
  AND source.current_content_revision_id = structure_check.content_revision_id
  AND source.current_snapshot_id = structure_check.snapshot_id
  AND structure_check.target_contract_version = sqlc.arg(target_contract_version)::int
  AND structure_check.structure_convention_set = sqlc.arg(convention_set)::text
ORDER BY structure_check.source_material_id;

-- name: SourceStructureDecisionCounts :many
-- The confirmed decisions on each Book's published analysis: the corrections
-- and the exclusions that do not carry over to a changed structure.
SELECT cai.source_material_id,
       (SELECT count(*) FROM occurrence_lemma_corrections o
         WHERE o.owner_id = cai.owner_id AND o.book_id = cai.book_id
           AND o.analysis_run_id = cai.analysis_run_id AND NOT o.excluded) AS lemma_corrections,
       (SELECT count(*) FROM occurrence_lemma_corrections o
         WHERE o.owner_id = cai.owner_id AND o.book_id = cai.book_id
           AND o.analysis_run_id = cai.analysis_run_id AND o.excluded) AS occurrence_exclusions
FROM current_analysis_identity cai
WHERE cai.owner_id = sqlc.arg(owner_id)::uuid
  AND cai.source_material_id = ANY(sqlc.arg(source_ids)::uuid[])
ORDER BY cai.source_material_id;

-- name: SourceStructureAdoptionSource :one
-- The exact source evidence a confirmation reads before it re-extracts the
-- retained bytes: the current revision and snapshot identity plus the retained
-- content, falling back to the source's own bytes when the revision holds none.
SELECT s.owner_id, s.id, s.language, s.source_identifier, s.title, s.media_type,
       CASE WHEN s.book_id IS NULL THEN '' ELSE s.book_id::text END AS book_id,
       CASE WHEN s.current_content_revision_id IS NULL THEN '' ELSE s.current_content_revision_id::text END AS content_revision_id,
       CASE WHEN s.current_snapshot_id IS NULL THEN '' ELSE s.current_snapshot_id::text END AS snapshot_id,
       (CASE WHEN r.revision_id IS NOT NULL THEN COALESCE(r.content_object_key, '') ELSE COALESCE(s.content_object_key, '') END)::text AS content_object_key,
       CASE WHEN r.revision_id IS NOT NULL THEN r.content ELSE s.content END::bytea AS retained_data
FROM source_materials s
LEFT JOIN source_content_revisions r
  ON r.owner_id = s.owner_id AND r.source_material_id = s.id
 AND r.revision_id = s.current_content_revision_id
WHERE s.owner_id = sqlc.arg(owner_id)::uuid AND s.id = sqlc.arg(source_material_id)::uuid;

-- Reading share (#3104, spec #3101, ADR 0152): what Book detail says about how
-- much of a Book's text the learner read, worked out from the placed pieces of
-- its linked Read spans. Every query is scoped to the owner.

-- name: ListBookReadingShareUnits :many
-- The units of the Book's current analysis's snapshot with their title, title
-- source, manifest id, whether Study selected them and the code-point length of
-- their stored text, in reading order. The length is the denominator of a
-- unit's share; the text itself is never sent. The title source and manifest id
-- let the caller name a unit that has no heading of its own by its place.
SELECT unit_id::text AS unit_id, unit_order, title, title_source, manifest_id, selected,
       char_length(text)::bigint AS text_length
  FROM source_material_units
 WHERE owner_id = sqlc.arg('owner')::uuid AND source_material_id = sqlc.arg('source')::uuid
   AND snapshot_id = sqlc.arg('snapshot')::uuid
 ORDER BY unit_order;

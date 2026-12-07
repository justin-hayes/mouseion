-- Highlight resolutions (#2903, spec #2896, ADR 0143): where each Highlight sits
-- in its linked Book's current analysis, and the sentences it covers. Every
-- query is scoped to the owner.

-- name: ListBookHighlightsToResolve :many
-- The Book's Highlights the resolution job resolves: the pending ones (the
-- highlights_to_resolve view): none yet, stale, or waiting for a link, the text
-- or an analysis that may have arrived; and every Highlight of the Book's
-- current generated Library file, which is resolved inside its spine file's
-- slice of the unit (#3395). The latter are resolved again on every run, not
-- only when pending: a resolution recorded under the whole-unit rule that
-- shipped before slicing cannot be told from a sliced one once stored, so each
-- classical Book's Highlights are re-resolved like the generation sweep (#3415
-- catch-up). Re-resolving an unchanged Highlight stores the same result.
-- The rows are locked, so an edit that arrives while the job runs waits for it
-- and then clears what the job stored, never the other way round.
SELECT h.id::text AS id, h.document_digest::text AS document_digest, h.pos0, h.pos1, h.text, h.text_edited
  FROM highlights h
  JOIN document_links k ON k.owner_id = h.owner_id AND k.document_digest = h.document_digest
  LEFT JOIN highlights_to_resolve p ON p.owner_id = h.owner_id AND p.highlight_id = h.id
  LEFT JOIN current_analysis_identity cai
    ON cai.owner_id = h.owner_id AND cai.book_id = k.book_id
  LEFT JOIN library_files lf
    ON lf.owner_id = cai.owner_id AND lf.book_id = cai.book_id
   AND lf.state = 'current' AND lf.provenance = 'generated'
   AND lf.content_revision_id = cai.content_revision_id
   AND lf.document_digest = h.document_digest
 WHERE k.owner_id = sqlc.arg('owner')::uuid AND k.book_id = sqlc.arg('book')::uuid
   AND (p.highlight_id IS NOT NULL OR lf.id IS NOT NULL)
 ORDER BY h.id
   FOR UPDATE OF h;

-- name: LockBookShared :exec
-- Holds the owner's Book shared until the transaction ends. Analysis publication
-- and unlinking lock the Book for update, so they wait for a resolution job that
-- holds it, and the job reads the analysis and the links they would change as
-- they stand until it commits. A Book that is gone locks nothing (no rows).
SELECT id FROM books
 WHERE owner_id = sqlc.arg('owner')::uuid AND id = sqlc.arg('id')::uuid
   FOR SHARE;

-- name: ListSnapshotUnitsForHighlights :many
-- The units of the extracted snapshot with their spine position and whether
-- Study includes them, in reading order.
SELECT unit_id, spine_index, selected, text
  FROM source_material_units
 WHERE owner_id = sqlc.arg('owner')::uuid AND source_material_id = sqlc.arg('source')::uuid
   AND snapshot_id = sqlc.arg('snapshot')::uuid
 ORDER BY unit_order;

-- name: ListUnitSentenceSpans :many
-- The analysed sentences of one unit of an analysis run, in order, with their
-- offsets in the unit's text.
SELECT sentence_ordinal, start_offset, end_offset
  FROM corpus_sentences
 WHERE owner_id = sqlc.arg('owner')::uuid AND analysis_run_id = sqlc.arg('analysis_run')::uuid
   AND corpus_id = sqlc.arg('corpus')::uuid AND unit_id = sqlc.arg('unit')
 ORDER BY sentence_ordinal;

-- name: ClearHighlightResolution :exec
-- Removes the Highlight's resolution and, with it, its covered sentences.
DELETE FROM highlight_resolutions
 WHERE highlight_id = sqlc.arg('highlight')::uuid
   AND highlight_id IN (SELECT id FROM highlights WHERE owner_id = sqlc.arg('owner')::uuid);

-- name: ClearHighlightResolutionByKey :exec
-- Removes the resolution and covered sentences of the owner's Highlight by
-- digest and key, as it is stored again: the upsert keeps the Highlight's id, so
-- an edited Highlight is found again from scratch.
DELETE FROM highlight_resolutions
 WHERE highlight_id IN (
       SELECT id FROM highlights
        WHERE owner_id = sqlc.arg('owner')::uuid AND document_digest = sqlc.arg('document') AND key = sqlc.arg('key'));

-- name: PutHighlightResolution :exec
-- Stores the Highlight's resolution, replacing an earlier one. The owner scopes
-- the Highlight. An unresolved Highlight names a reason; a resolved one names the
-- analysis run, the corpus, the unit and the span.
INSERT INTO highlight_resolutions (highlight_id, analysis_run_id, reason, corpus_id, unit_id, span_start, span_end)
SELECT h.id, sqlc.narg('analysis_run')::uuid, sqlc.narg('reason')::text, sqlc.narg('corpus')::uuid,
       sqlc.narg('unit')::text, sqlc.narg('span_start')::bigint, sqlc.narg('span_end')::bigint
  FROM highlights h
 WHERE h.owner_id = sqlc.arg('owner')::uuid AND h.id = sqlc.arg('highlight')::uuid
ON CONFLICT (highlight_id) DO UPDATE
   SET analysis_run_id = EXCLUDED.analysis_run_id, reason = EXCLUDED.reason, corpus_id = EXCLUDED.corpus_id,
       unit_id = EXCLUDED.unit_id, span_start = EXCLUDED.span_start, span_end = EXCLUDED.span_end,
       resolved_at = now();

-- name: PutHighlightSentences :exec
-- Stores the sentences a resolved Highlight covers.
INSERT INTO highlight_sentences (owner_id, highlight_id, analysis_run_id, corpus_id, unit_id, sentence_ordinal)
SELECT sqlc.arg('owner')::uuid, sqlc.arg('highlight')::uuid, sqlc.arg('analysis_run')::uuid, sqlc.arg('corpus')::uuid,
       sqlc.arg('unit'), o
  FROM unnest(sqlc.arg('ordinals')::bigint[]) AS o
ON CONFLICT (highlight_id, sentence_ordinal) DO NOTHING;

-- name: LockDocumentHighlights :exec
-- Waits for a resolution job holding the digest's Highlights, so an unlink
-- clears after it and its result cannot overwrite the clear.
SELECT 1 FROM highlights
 WHERE owner_id = sqlc.arg('owner')::uuid AND document_digest = sqlc.arg('document')
 ORDER BY id FOR UPDATE;

-- name: ClearDocumentHighlightResolutions :exec
-- Returns the resolutions of the digest's Highlights to unresolved for want of a
-- link, as the Document's link is removed, and drops their covered sentences.
-- The Highlights stay: the owner scopes them, and linking the digest again
-- resolves them against its Book.
WITH dropped AS (
    DELETE FROM highlight_sentences s
     USING highlights h
     WHERE s.highlight_id = h.id AND h.owner_id = sqlc.arg('owner')::uuid AND h.document_digest = sqlc.arg('document')
)
UPDATE highlight_resolutions r
   SET analysis_run_id = NULL, reason = 'no_link', corpus_id = NULL, unit_id = NULL, span_start = NULL, span_end = NULL,
       resolved_at = now()
  FROM highlights h
 WHERE h.id = r.highlight_id AND h.owner_id = sqlc.arg('owner')::uuid AND h.document_digest = sqlc.arg('document');

-- name: ListBooksWithHighlightsToResolve :many
-- The Books with a Highlight the resolution job resolves: the pending ones (the
-- highlights_to_resolve view), and every Book with a Highlight of its current
-- generated Library file, which is resolved inside its spine file's slice
-- (#3395) and so is re-resolved at each start, like the generation sweep. It
-- reports how many Highlights there are and when the latest arrived: a revision
-- that changes when another Highlight arrives or the Book's analysis changes.
SELECT k.owner_id::text AS owner_id, k.book_id::text AS book_id,
       count(DISTINCT h.id)::bigint AS pending, max(h.received_at)::timestamptz AS latest,
       coalesce(max(cai.analysis_run_id::text), '')::text AS analysis_run
  FROM highlights h
  JOIN document_links k ON k.owner_id = h.owner_id AND k.document_digest = h.document_digest
  LEFT JOIN highlights_to_resolve p ON p.owner_id = h.owner_id AND p.highlight_id = h.id
  LEFT JOIN current_analysis_identity cai
    ON cai.owner_id = h.owner_id AND cai.book_id = k.book_id
  LEFT JOIN library_files lf
    ON lf.owner_id = cai.owner_id AND lf.book_id = cai.book_id
   AND lf.state = 'current' AND lf.provenance = 'generated'
   AND lf.content_revision_id = cai.content_revision_id
   AND lf.document_digest = h.document_digest
 WHERE p.highlight_id IS NOT NULL OR lf.id IS NOT NULL
 GROUP BY k.owner_id, k.book_id
 ORDER BY k.owner_id, k.book_id;

-- name: CountBookHighlightsToResolve :one
-- How many of one Book's Highlights are pending (the highlights_to_resolve
-- view), and when the latest arrived: the revision a write queues the Book's
-- resolution under. It reads pending only, never the re-resolution of a current
-- generated file's Highlights that the startup catch-up adds, so a write queues
-- work only when it changed what a resolution depends on.
SELECT count(*)::bigint AS pending, coalesce(max(p.received_at), 'epoch')::timestamptz AS latest,
       coalesce(max(p.current_run_id::text), '')::text AS analysis_run
  FROM highlights_to_resolve p
 WHERE p.owner_id = sqlc.arg('owner')::uuid AND p.book_id = sqlc.arg('book')::uuid;

-- name: IsSentenceHighlighted :one
-- Whether any of the owner's Highlights covers the sentence of the unit in the
-- Book's current analysis: the question features built on Highlights ask. A
-- Highlight resolved against another analysis covers nothing.
SELECT EXISTS (
    SELECT 1
      FROM current_analysis_identity cai
      JOIN highlight_sentences s ON s.owner_id = cai.owner_id AND s.analysis_run_id = cai.analysis_run_id AND s.corpus_id = cai.corpus_id
     WHERE cai.owner_id = sqlc.arg('owner')::uuid AND cai.book_id = sqlc.arg('book')::uuid
       AND s.unit_id = sqlc.arg('unit') AND s.sentence_ordinal = sqlc.arg('sentence_ordinal')::bigint)::boolean AS highlighted;

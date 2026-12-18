-- A progress_sync Position report is anchored to the sentence of the Book's
-- current analysis where its xpointer falls (#2928). The anchor belongs to its
-- report, so deleting the report deletes it. Reports whose Document digest is
-- not one the current content revision accepts (its digest set, ADR 0149) are
-- left out: they name another file, which could not anchor.

-- name: GetBookPositionAnchorSource :one
-- The bytes' reference and extraction contract of the content revision the
-- Book's current analysis was built from; content is the legacy bytea fallback
-- for rows the backfill has not reached. The matched Markup convention records
-- which producer convention the snapshot's extraction matched.
SELECT rev.content, COALESCE(rev.content_object_key, '')::text AS content_object_key, snap.schema_version,
       COALESCE(snap.matched_convention_identity, '')::text AS matched_convention_identity,
       COALESCE(snap.matched_convention_version, 0) AS matched_convention_version
  FROM current_analysis_identity ca
  JOIN source_content_revisions rev ON rev.owner_id = ca.owner_id AND rev.revision_id = ca.content_revision_id
  JOIN source_material_unit_snapshots snap ON snap.owner_id = ca.owner_id AND snap.source_material_id = ca.source_material_id AND snap.snapshot_id = ca.snapshot_id
 WHERE ca.owner_id = sqlc.arg('owner')::uuid AND ca.book_id = sqlc.arg('book')::uuid;

-- name: ListBookReportsToAnchor :many
-- The Book's progress_sync reports for the current content revision that have
-- no anchor or an anchor from an earlier analysis, oldest first. On the
-- ship-time catch-up (catch_up), a report from the current generated classical
-- Library file whose anchor is only its unit is tried again: the file's bytes
-- may have been missing when it was anchored (#3416).
SELECT r.id, r.document_digest::text AS document_digest, r.progress::text AS progress
  FROM current_analysis_identity ca
  JOIN source_content_revisions rev ON rev.owner_id = ca.owner_id AND rev.revision_id = ca.content_revision_id
  JOIN reading_position_reports r ON r.owner_id = ca.owner_id AND r.book_id = ca.book_id
                                 AND r.source = 'progress_sync'
                                 AND EXISTS (SELECT 1 FROM source_content_revision_document_digests d
                                              WHERE d.owner_id = rev.owner_id AND d.revision_id = rev.revision_id AND d.document_digest = r.document_digest)
  LEFT JOIN reading_position_anchors a ON a.report_id = r.id
  LEFT JOIN library_files lf
    ON lf.owner_id = ca.owner_id AND lf.book_id = ca.book_id
   AND lf.state = 'current' AND lf.provenance = 'generated'
   AND lf.content_revision_id = ca.content_revision_id
   AND lf.document_digest = r.document_digest
 WHERE ca.owner_id = sqlc.arg('owner')::uuid AND ca.book_id = sqlc.arg('book')::uuid
   AND (a.report_id IS NULL OR a.analysis_run_id <> ca.analysis_run_id
        OR (sqlc.arg('catch_up')::boolean AND a.precision = 'unit' AND lf.id IS NOT NULL))
 ORDER BY r.id;

-- name: CountBookReportsToAnchor :one
-- How many of the Book's reports await an anchor, the newest of them, and the
-- analysis run they would anchor to. Pending is 0 for a Book with no analysis.
SELECT count(r.id)::bigint AS pending, COALESCE(max(r.id), 0)::bigint AS latest, COALESCE(max(ca.analysis_run_id::text), '')::text AS analysis_run
  FROM current_analysis_identity ca
  JOIN source_content_revisions rev ON rev.owner_id = ca.owner_id AND rev.revision_id = ca.content_revision_id
  JOIN reading_position_reports r ON r.owner_id = ca.owner_id AND r.book_id = ca.book_id
                                 AND r.source = 'progress_sync'
                                 AND EXISTS (SELECT 1 FROM source_content_revision_document_digests d
                                              WHERE d.owner_id = rev.owner_id AND d.revision_id = rev.revision_id AND d.document_digest = r.document_digest)
  LEFT JOIN reading_position_anchors a ON a.report_id = r.id
 WHERE ca.owner_id = sqlc.arg('owner')::uuid AND ca.book_id = sqlc.arg('book')::uuid AND (a.report_id IS NULL OR a.analysis_run_id <> ca.analysis_run_id);

-- name: ListBooksWithReportsToAnchor :many
-- Every Book with reports awaiting an anchor, for the catch-up at startup. It
-- also names a Book with a report from its current generated classical Library
-- file anchored only to its unit, so the catch-up retries a file whose bytes
-- were missing (#3416).
SELECT ca.owner_id::text AS owner_id, ca.book_id::text AS book_id, count(r.id)::bigint AS pending,
       max(r.id)::bigint AS latest, ca.analysis_run_id::text AS analysis_run
  FROM current_analysis_identity ca
  JOIN source_content_revisions rev ON rev.owner_id = ca.owner_id AND rev.revision_id = ca.content_revision_id
  JOIN reading_position_reports r ON r.owner_id = ca.owner_id AND r.book_id = ca.book_id
                                 AND r.source = 'progress_sync'
                                 AND EXISTS (SELECT 1 FROM source_content_revision_document_digests d
                                              WHERE d.owner_id = rev.owner_id AND d.revision_id = rev.revision_id AND d.document_digest = r.document_digest)
  LEFT JOIN reading_position_anchors a ON a.report_id = r.id
  LEFT JOIN library_files lf
    ON lf.owner_id = ca.owner_id AND lf.book_id = ca.book_id
   AND lf.state = 'current' AND lf.provenance = 'generated'
   AND lf.content_revision_id = ca.content_revision_id
   AND lf.document_digest = r.document_digest
 WHERE (a.report_id IS NULL OR a.analysis_run_id <> ca.analysis_run_id
        OR (a.precision = 'unit' AND lf.id IS NOT NULL))
 GROUP BY ca.owner_id, ca.book_id, ca.analysis_run_id
 ORDER BY ca.owner_id, ca.book_id;

-- name: ListBookRevisionDocumentDigests :many
-- The Document digests the content revision the Book's current analysis was
-- built from accepts, in order.
SELECT d.document_digest::text AS document_digest
  FROM current_analysis_identity ca
  JOIN source_content_revision_document_digests d ON d.owner_id = ca.owner_id AND d.revision_id = ca.content_revision_id
 WHERE ca.owner_id = sqlc.arg('owner')::uuid AND ca.book_id = sqlc.arg('book')::uuid
 ORDER BY d.document_digest;

-- name: GetSnapshotUnitText :one
-- The text of one unit of an extracted snapshot.
SELECT text
  FROM source_material_units
 WHERE owner_id = sqlc.arg('owner')::uuid AND source_material_id = sqlc.arg('source')::uuid
   AND snapshot_id = sqlc.arg('snapshot')::uuid AND unit_id = sqlc.arg('unit');

-- name: ListUnitSentences :many
-- The analysed sentences of one unit, in text order. A unit left out of Study
-- has none.
SELECT sentence_ordinal, sentence_text, start_offset, end_offset
  FROM corpus_sentences
 WHERE owner_id = sqlc.arg('owner')::uuid AND analysis_run_id = sqlc.arg('analysis_run')::uuid
   AND corpus_id = sqlc.arg('corpus')::uuid AND unit_id = sqlc.arg('unit')
 ORDER BY sentence_ordinal;

-- name: PutPositionAnchor :execrows
-- Anchors a report of the owner's Book. A report that no longer exists, as a
-- thinned one does not, stores nothing; one already anchored keeps its anchor
-- unless that is from another analysis run, which the new one replaces, or is
-- only its unit while the new anchor names a character, which the ship-time
-- catch-up improves when the file it could not read is back. An anchor for a run
-- that is no longer the Book's current one is not stored, so a slow job never
-- overwrites a newer anchor.
INSERT INTO reading_position_anchors (report_id, owner_id, analysis_run_id, corpus_id, unit_id, unit_offset, sentence_ordinal, precision, resolved_at)
SELECT r.id, r.owner_id, sqlc.arg('analysis_run')::uuid, sqlc.arg('corpus')::uuid, sqlc.arg('unit'),
       sqlc.narg('unit_offset')::bigint, sqlc.narg('sentence_ordinal')::bigint, sqlc.arg('precision')::text, sqlc.arg('resolved_at')::timestamptz
  FROM reading_position_reports r
 WHERE r.id = sqlc.arg('report')::bigint AND r.owner_id = sqlc.arg('owner')::uuid AND r.book_id = sqlc.arg('book')::uuid
   AND EXISTS (SELECT 1 FROM book_current_analyses p WHERE p.owner_id = r.owner_id AND p.book_id = r.book_id AND p.analysis_run_id = sqlc.arg('analysis_run')::uuid)
ON CONFLICT (report_id) DO UPDATE
   SET analysis_run_id = excluded.analysis_run_id, corpus_id = excluded.corpus_id, unit_id = excluded.unit_id,
       unit_offset = excluded.unit_offset, sentence_ordinal = excluded.sentence_ordinal,
       precision = excluded.precision, resolved_at = excluded.resolved_at
 WHERE reading_position_anchors.analysis_run_id <> excluded.analysis_run_id
    OR (reading_position_anchors.precision = 'unit' AND excluded.precision <> 'unit');

-- name: GetReportSentence :one
-- The sentence one Position report of the Book is anchored to, when its anchor
-- is for the Book's current analysis and names a sentence (any precision but
-- unit).
SELECT s.sentence_ordinal, s.sentence_text, a.precision
  FROM reading_position_anchors a
  JOIN current_analysis_identity ca ON ca.owner_id = a.owner_id AND ca.book_id = sqlc.arg('book')::uuid
                                   AND ca.analysis_run_id = a.analysis_run_id AND ca.corpus_id = a.corpus_id
  JOIN corpus_sentences s ON s.owner_id = a.owner_id AND s.analysis_run_id = a.analysis_run_id
                         AND s.corpus_id = a.corpus_id AND s.unit_id = a.unit_id AND s.sentence_ordinal = a.sentence_ordinal
 WHERE a.report_id = sqlc.arg('report')::bigint AND a.owner_id = sqlc.arg('owner')::uuid AND a.precision <> 'unit';

-- name: DeleteStalePositionAnchor :exec
-- A report that no longer names a unit has no anchor: its anchor from an
-- earlier analysis run goes, so it is not mistaken for a placement.
DELETE FROM reading_position_anchors a
 USING reading_position_reports r
 WHERE a.report_id = sqlc.arg('report')::bigint AND r.id = a.report_id
   AND r.owner_id = sqlc.arg('owner')::uuid AND r.book_id = sqlc.arg('book')::uuid
   AND a.analysis_run_id <> sqlc.arg('analysis_run')::uuid;

-- name: CountPositionAnchors :one
-- How many anchors the owner's Book has, over its reports.
SELECT count(*)::bigint
  FROM reading_position_anchors a
  JOIN reading_position_reports r ON r.id = a.report_id
 WHERE r.owner_id = sqlc.arg('owner')::uuid AND r.book_id = sqlc.arg('book')::uuid;

-- Push from Calibre (ADR 0144, spec #2934). Every query is scoped to the owner.

-- name: GetCalibreBookAliasForUpdate :one
-- The owner's Book for a Calibre book UUID, locked.
SELECT book_id::text AS book_id
  FROM book_aliases
 WHERE owner_id = sqlc.arg('owner')
   AND alias_type = 'calibre_book'
   AND value = sqlc.arg('uuid')
 FOR UPDATE;

-- name: InsertCalibreBookAlias :exec
INSERT INTO book_aliases(owner_id, book_id, alias_type, namespace, value)
VALUES (sqlc.arg('owner'), sqlc.arg('book'), 'calibre_book', sqlc.arg('namespace'), sqlc.arg('uuid'));

-- name: InsertPendingLibraryFile :one
INSERT INTO library_files(owner_id, book_id, state, sha256, document_digest, size_bytes, calibre_library_id, main_text_confirmed_at)
VALUES (sqlc.arg('owner'), sqlc.arg('book'), 'pending', sqlc.arg('sha256'), sqlc.arg('document_digest'), sqlc.arg('size_bytes'), sqlc.arg('calibre_library'), sqlc.narg('main_text_confirmed_at')::timestamptz)
RETURNING id::text AS id;

-- name: GetPendingLibraryFile :one
SELECT id::text AS id, book_id::text AS book_id, sha256, document_digest, size_bytes, received_at, calibre_library_id::text AS calibre_library_id, main_text_confirmed_at
  FROM library_files
 WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book') AND state = 'pending';

-- name: DeletePendingLibraryFile :one
-- Drops the Book's pending Library file row, which a newer push replaces.
DELETE FROM library_files
 WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book') AND state = 'pending'
RETURNING sha256;

-- name: DeleteCurrentLibraryFile :one
-- Drops the Book's current Library file row, which the file just imported is
-- about to replace. The content revision it names is not touched.
DELETE FROM library_files
 WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book') AND state = 'current'
RETURNING sha256;

-- name: InsertCurrentLibraryFile :exec
-- Records an imported file as the Book's current Library file when a newer
-- push replaced its pending row during the import.
INSERT INTO library_files(owner_id, book_id, state, sha256, document_digest, size_bytes, received_at, became_current_at, calibre_library_id, content_revision_id, main_text_confirmed_at)
VALUES (sqlc.arg('owner'), sqlc.arg('book'), 'current', sqlc.arg('sha256'), sqlc.arg('document_digest'), sqlc.arg('size_bytes'),
        sqlc.arg('received_at'), now(), sqlc.arg('calibre_library'), sqlc.arg('revision'), sqlc.narg('main_text_confirmed_at')::timestamptz);

-- name: InsertGeneratedCurrentLibraryFile :one
-- Records a generated classical file as the Book's current Library file for the
-- content revision its analysis was published in. A generated file has no
-- Calibre library and names the generator version that made its bytes. The id
-- keys the text ranges the generator reported for its text spine files.
-- replaced_previous marks a file that replaced an earlier generated one, which
-- Book detail reports as the replace-on-Device notice (ticket #3413).
INSERT INTO library_files(owner_id, book_id, state, sha256, document_digest, size_bytes, received_at, became_current_at, provenance, generator_version, content_revision_id, replaced_previous)
VALUES (sqlc.arg('owner'), sqlc.arg('book'), 'current', sqlc.arg('sha256'), sqlc.arg('document_digest'), sqlc.arg('size_bytes'),
        now(), now(), 'generated', sqlc.arg('generator_version'), sqlc.arg('revision'), sqlc.arg('replaced_previous'))
RETURNING id::text AS id;

-- name: InsertLibraryFileTextRange :exec
-- Records one text spine file's half-open unit rune span for a generated
-- Library file. A pushed Library file has no rows here.
INSERT INTO library_file_text_ranges(library_file_id, spine_index, start_offset, end_offset)
VALUES (sqlc.arg('library_file_id'), sqlc.arg('spine_index'), sqlc.arg('start_offset'), sqlc.arg('end_offset'));

-- name: GetCurrentLibraryFileForGeneration :one
-- The Book's current Library file, locked while a generated replacement decides
-- whether its bytes differ. An absent row means generation makes the first
-- file.
SELECT sha256, provenance
  FROM library_files
 WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book') AND state = 'current'
 FOR UPDATE;

-- name: GetCurrentGeneratedLibraryFile :one
-- The Book's current generated Library file, its Document digest and the
-- SHA-256 its bytes are kept under, when that file belongs to the content
-- revision of the current analysis. A generated file from another revision is
-- superseded: its ranges place no Device data (#3395, ADR 0163 decisions 12 and
-- 14).
SELECT lf.id::text AS id, lf.document_digest::text AS document_digest, lf.sha256
  FROM library_files lf
  JOIN current_analysis_identity cai
    ON cai.owner_id = lf.owner_id AND cai.book_id = lf.book_id
   AND cai.content_revision_id = lf.content_revision_id
 WHERE lf.owner_id = sqlc.arg('owner')::uuid
   AND lf.book_id = sqlc.arg('book')::uuid
   AND lf.state = 'current'
   AND lf.provenance = 'generated';

-- name: ListLibraryFileTextRanges :many
-- The unit rune span each text spine file of a generated Library file holds, in
-- spine order (#3395). A pushed Library file has no rows here.
SELECT spine_index, start_offset, end_offset
  FROM library_file_text_ranges
 WHERE library_file_id = sqlc.arg('library_file')::uuid
 ORDER BY spine_index;

-- name: GetBookGeneratedFileReplacement :one
-- Whether the Book's current generated Library file replaced an earlier
-- generated file after a confirmed Analysis update, which Book detail reports
-- as the replace-on-Device notice (ticket #3413).
SELECT COALESCE((
    SELECT replaced_previous
      FROM library_files
     WHERE owner_id = sqlc.arg('owner')::uuid AND book_id = sqlc.arg('book')::uuid
       AND state = 'current' AND provenance = 'generated'
), false)::boolean AS replaced_previous;

-- name: ListBookGeneratedLibraryFileDocumentDigests :many
-- The Document digests of the owner's Book that belong to Library files Mouseion
-- generated, current or superseded, including a file from an older content
-- revision after a source-pin change. A current generated file names its
-- provenance. An older one has no row left: a classical Book's content revisions
-- keep their digests in their accepted sets, and every digest a classical Book's
-- revision accepts is generated, because a classical Book's Library file is
-- generated rather than pushed. A Book with no Reading unit sees only the
-- provenance rows, so a pushed file that shares a Book is never mistaken for a
-- generated one.
SELECT digests.document_digest::text AS document_digest
  FROM (
        SELECT f.document_digest
          FROM library_files f
         WHERE f.owner_id = sqlc.arg('owner')::uuid
           AND f.book_id = sqlc.arg('book')::uuid
           AND f.provenance = 'generated'
        UNION
        SELECT d.document_digest
          FROM source_materials s
          JOIN source_content_revisions r
            ON r.owner_id = s.owner_id AND r.source_material_id = s.id
          JOIN source_content_revision_document_digests d
            ON d.owner_id = r.owner_id AND d.revision_id = r.revision_id
         WHERE s.owner_id = sqlc.arg('owner')::uuid
           AND s.book_id = sqlc.arg('book')::uuid
           AND EXISTS (
               SELECT 1
                 FROM book_reading_units bru
                WHERE bru.owner_id = s.owner_id AND bru.book_id = s.book_id)
       ) digests
 ORDER BY digests.document_digest;

-- name: GetBookCurrentAnalysisForGeneration :one
-- The Book's current completed analysis, the content revision its classical
-- Library file is generated into, and the prepared definition's own source pin
-- and interpretation version. A prepared row for the published run is required:
-- a pending Analysis update's newer pin must never be cut against the
-- published sentences.
SELECT cai.analysis_run_id::text AS analysis_run_id, cai.corpus_id::text AS corpus_id,
       cai.content_revision_id::text AS content_revision_id,
       prepared.source_file_sha256 AS source_file_sha256,
       prepared.interpretation_version AS interpretation_version,
       prepared.definition_revision AS definition_revision,
       COALESCE(source.file_name, '') AS source_file_name
  FROM current_analysis_identity cai
  JOIN classical_prepared_definitions prepared
    ON prepared.owner_id = cai.owner_id AND prepared.book_id = cai.book_id
   AND prepared.analysis_run_id = cai.analysis_run_id
  LEFT JOIN classical_sources source ON source.sha256 = prepared.source_file_sha256
 WHERE cai.owner_id = sqlc.arg('owner')::uuid AND cai.book_id = sqlc.arg('book')::uuid;

-- name: HasCurrentGeneratedLibraryFile :one
-- Whether the Book's current content revision already has a generated Library
-- file. A generated file belongs to the revision it was made in, so a file for
-- an older revision does not cover the current one.
SELECT EXISTS(
    SELECT 1
      FROM current_analysis_identity cai
      JOIN library_files lf
        ON lf.owner_id = cai.owner_id AND lf.book_id = cai.book_id
       AND lf.state = 'current' AND lf.provenance = 'generated'
       AND lf.content_revision_id = cai.content_revision_id
     WHERE cai.owner_id = sqlc.arg('owner')::uuid
       AND cai.book_id = sqlc.arg('book')::uuid
);

-- name: PromoteLibraryFile :execrows
-- Makes the Book's pending Library file current, recording the content revision
-- imported from it and when it became current. A file already current, or replaced, matches nothing.
UPDATE library_files
   SET state = 'current', content_revision_id = sqlc.arg('revision'), became_current_at = now()
 WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book') AND id = sqlc.arg('id') AND state = 'pending';

-- name: UpsertBookPushProvenance :exec
INSERT INTO book_push_provenance(owner_id, book_id, calibre_library_id, pushed_at)
VALUES (sqlc.arg('owner'), sqlc.arg('book'), sqlc.arg('calibre_library'), now())
ON CONFLICT (owner_id, book_id) DO UPDATE
   SET calibre_library_id = excluded.calibre_library_id, pushed_at = excluded.pushed_at;

-- name: GetBookPushProvenanceLibrary :one
SELECT calibre_library_id::text AS calibre_library_id
  FROM book_push_provenance
 WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book');

-- name: TouchCalibreLibraryPush :exec
UPDATE calibre_libraries
   SET last_push_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: GetCurrentPushedLibraryFileSHA256 :one
-- The SHA-256 of the Book's current Library file, resolved by its Calibre-book
-- alias (ADR 0205 §2). A new or changed push compares its bytes with this one.
SELECT lf.sha256
  FROM book_aliases ba
  JOIN library_files lf
    ON lf.owner_id = ba.owner_id AND lf.book_id = ba.book_id
 WHERE ba.owner_id = sqlc.arg('owner')
   AND ba.alias_type = 'calibre_book'
   AND ba.value = sqlc.arg('uuid')
   AND lf.state = 'current';

-- name: LockCurrentPushedLibraryFileSHA256 :one
-- The SHA-256 of the Book's current Library file, with the row locked until the
-- transaction commits, so a push relying on the same-bytes exemption revalidates
-- it against the state it writes (ADR 0205 §2).
SELECT lf.sha256
  FROM book_aliases ba
  JOIN library_files lf
    ON lf.owner_id = ba.owner_id AND lf.book_id = ba.book_id
 WHERE ba.owner_id = sqlc.arg('owner')
   AND ba.alias_type = 'calibre_book'
   AND ba.value = sqlc.arg('uuid')
   AND lf.state = 'current'
 FOR UPDATE OF lf;

-- name: GetBookLibraryFileStateBySHA256 :one
-- Whether the Book's current or pending Library file is the SHA-256, and which.
SELECT state
  FROM library_files
 WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book') AND sha256 = sqlc.arg('sha256')
 ORDER BY state
 LIMIT 1;

-- name: LibraryFileSHA256Referenced :one
-- A new kind of file must be added here and to ReferencedObjectKeys in
-- object_references.sql, so the sweep keeps its objects and check-objects
-- verifies them.
SELECT EXISTS (SELECT 1 FROM library_files WHERE sha256 = sqlc.arg('sha256'));

-- name: GetBookPushProvenance :one
SELECT l.name AS library_name, p.pushed_at
  FROM book_push_provenance p
  JOIN calibre_libraries l ON l.id = p.calibre_library_id AND l.owner_id = p.owner_id
 WHERE p.owner_id = sqlc.arg('owner') AND p.book_id = sqlc.arg('book');

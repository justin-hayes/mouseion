-- Object-reference queries for the unreferenced-object sweep (ADR 0199 §5) and
-- the check-objects command.
-- Each reference query reports whether any row of any owner names the full
-- bucket key.
--
-- A new kind of file must be added to the reference checks and to
-- ReferencedObjectKeys below, and to persistence.ObjectReferenced and
-- persistence.ReferencedObjectKeys, so the sweep keeps its objects and
-- check-objects verifies them.

-- name: SourceObjectKeyReferenced :one
SELECT EXISTS (
    SELECT 1 FROM source_materials sm WHERE sm.content_object_key = sqlc.arg('object_key')
    UNION ALL
    SELECT 1 FROM source_content_revisions scr WHERE scr.content_object_key = sqlc.arg('object_key')
);

-- name: BookCoverObjectKeyReferenced :one
SELECT EXISTS (
    SELECT 1 FROM book_covers WHERE bytes_object_key = sqlc.arg('object_key')
);

-- A new kind of file must also be added to the reference checks above.
-- name: ReferencedObjectKeys :many
SELECT key::text AS key FROM (
    SELECT 'library-files/' || sha256 AS key FROM library_files
    UNION
    SELECT content_object_key AS key FROM source_materials
    UNION
    SELECT content_object_key AS key FROM source_content_revisions
    UNION
    SELECT bytes_object_key AS key FROM book_covers
) AS referenced
ORDER BY key;

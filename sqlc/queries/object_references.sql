-- Object-reference checks for the unreferenced-object sweep (ADR 0199 §5).
-- Each query reports whether any row of any owner names the full bucket key.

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

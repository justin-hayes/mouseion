-- Book, membership, and alias identity queries. Domain-level conflict and
-- ownership decisions remain in the persistence methods.

-- name: ListStudyLanguages :many
WITH chosen_languages AS (
  SELECT DISTINCT b.language_tag AS language
  FROM books b
  JOIN book_membership m ON m.owner_id = b.owner_id AND m.book_id = b.id AND m.state = 'active'
  WHERE b.owner_id = $1 AND b.language_state = 'chosen' AND b.language_tag <> ''
)
SELECT c.language, COALESCE(NULLIF(s.display_name, ''), c.language) AS display_name
FROM chosen_languages c
LEFT JOIN supported_languages s ON s.language = c.language
ORDER BY COALESCE(NULLIF(s.display_name, ''), c.language), c.language;

-- name: GetBook :one
SELECT id::text, owner_id::text, title, author, metadata_provenance, language_state,
       COALESCE(language_tag, '') AS language_tag, created_at, updated_at
FROM books WHERE owner_id = $1 AND id = $2;

-- name: InsertBook :one
INSERT INTO books(owner_id, title, author, metadata_provenance, language_state, language_tag)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id::text, owner_id::text, title, author, metadata_provenance, language_state,
           COALESCE(language_tag, '') AS language_tag, created_at, updated_at;

-- name: InsertBookMembership :exec
INSERT INTO book_membership(owner_id, book_id, state, activated_at)
VALUES ($1, $2, 'active', now());

-- name: GetBookMembershipForUpdate :one
SELECT state
FROM book_membership
WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book')
FOR UPDATE;

-- name: UpdateBookMetadata :one
UPDATE books
SET title = $3, author = $4, language_state = $5, language_tag = $6, updated_at = now()
WHERE owner_id = $1 AND id = $2
RETURNING id::text, owner_id::text, title, author, metadata_provenance, language_state,
          COALESCE(language_tag, '') AS language_tag, created_at, updated_at;

-- name: DeleteBookGoalsExceptLanguage :exec
DELETE FROM primary_goals WHERE owner_id = $1 AND book_id = $2 AND language <> $3;

-- name: DeleteBookGoals :exec
DELETE FROM primary_goals WHERE owner_id = $1 AND book_id = $2;

-- name: ActivateBookMembership :exec
INSERT INTO book_membership(owner_id, book_id, state, activated_at)
VALUES ($1, $2, 'active', now())
ON CONFLICT(owner_id, book_id) DO UPDATE SET
  state = 'active',
  activated_at = CASE WHEN book_membership.state = 'removed' THEN now() ELSE book_membership.activated_at END,
  removed_at = NULL;

-- name: RemoveBookMembership :exec
INSERT INTO book_membership(owner_id, book_id, state, removed_at)
VALUES ($1, $2, 'removed', now())
ON CONFLICT(owner_id, book_id) DO UPDATE SET
  state = 'removed',
  removed_at = CASE WHEN book_membership.state = 'removed' THEN book_membership.removed_at ELSE now() END;

-- name: GetBookByAlias :one
SELECT b.id::text, b.owner_id::text, b.title, b.author, b.metadata_provenance, b.language_state,
       COALESCE(b.language_tag, '') AS language_tag, b.created_at, b.updated_at
FROM books b
JOIN book_aliases a ON a.owner_id = b.owner_id AND a.book_id = b.id
WHERE a.owner_id = $1 AND a.namespace = $2 AND a.value = $3;

-- name: InsertBookAlias :one
INSERT INTO book_aliases(owner_id, book_id, alias_type, namespace, value)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT(owner_id, namespace, value) WHERE connection_id IS NULL DO NOTHING
RETURNING id::text;

-- name: GetUnscopedAliasBookForUpdate :one
SELECT (COALESCE(book_id::text, ''))::text AS book_id
FROM book_aliases
WHERE owner_id = $1 AND namespace = $2 AND value = $3 AND connection_id IS NULL
FOR UPDATE;

-- name: GetSourceMaterialBookForUpdate :one
SELECT (COALESCE(book_id::text, ''))::text AS book_id
FROM source_materials
WHERE owner_id = $1 AND id = $2
FOR UPDATE;

-- name: GetSourceMaterialBookByIdentifierForUpdate :one
SELECT (COALESCE(book_id::text, ''))::text AS book_id
FROM source_materials
WHERE owner_id = $1 AND source_identifier = $2
FOR UPDATE;

-- name: SetSourceMaterialBook :exec
UPDATE source_materials SET book_id = $3 WHERE owner_id = $1 AND id = $2;

-- name: GetBookMetadata :one
SELECT title, author, language_state, COALESCE(language_tag, '') AS language_tag
FROM books WHERE owner_id = $1 AND id = $2;

-- name: GetBookByUnscopedAliasForUpdate :one
SELECT b.id::text, b.owner_id::text, b.title, b.author, b.metadata_provenance, b.language_state,
       COALESCE(b.language_tag, '') AS language_tag, b.created_at, b.updated_at
FROM books b
JOIN book_aliases a ON a.owner_id = b.owner_id AND a.book_id = b.id
WHERE a.owner_id = $1 AND a.namespace = $2 AND a.value = $3 AND a.connection_id IS NULL
FOR UPDATE OF b, a;

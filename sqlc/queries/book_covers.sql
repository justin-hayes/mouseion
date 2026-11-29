-- A Book's cover resolves through the Catalog entry it selected (ADR 0130).
-- book_covers is only the selection pointer; the image and its retrieval state
-- live in catalog_entry_covers. Cover bytes are read only by the authenticated
-- cover endpoint; every other projection is byte-free.

-- name: GetBookCover :one
SELECT state, width, height
FROM book_cover_states
WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book');

-- name: GetBookCoverResource :one
-- A pushed cover is preferred over the selected Catalog entry's image; a pushed
-- Book never reads a Catalog entry's image (ADR 0144).
SELECT owner_id, book_id, media_type, content_hash, width, height, bytes
FROM (
    SELECT p.owner_id::text AS owner_id, p.book_id::text AS book_id, p.media_type::text AS media_type,
           p.content_hash::text AS content_hash, p.width::int4 AS width, p.height::int4 AS height, p.bytes AS bytes, 0 AS priority
    FROM book_pushed_covers p
    WHERE p.owner_id = sqlc.arg('owner') AND p.book_id = sqlc.arg('book')
    UNION ALL
    SELECT bc.owner_id::text, bc.book_id::text, c.media_type, c.content_hash, c.width, c.height, c.bytes, 1
    FROM book_covers bc
    JOIN catalog_entry_covers c
      ON c.owner_id = bc.owner_id
     AND c.connection_id = bc.selected_connection_id
     AND c.entry_identifier = bc.selected_source_identifier
     AND c.state = 'available'
    WHERE bc.owner_id = sqlc.arg('owner') AND bc.book_id = sqlc.arg('book')
      AND NOT EXISTS (SELECT 1 FROM book_push_provenance pp WHERE pp.owner_id = bc.owner_id AND pp.book_id = bc.book_id)
) AS covers
ORDER BY priority
LIMIT 1;

-- name: GetActiveBookCoverResource :one
-- As GetBookCoverResource, for an active member only.
SELECT owner_id, book_id, media_type, content_hash, width, height, bytes
FROM (
    SELECT p.owner_id::text AS owner_id, p.book_id::text AS book_id, p.media_type::text AS media_type,
           p.content_hash::text AS content_hash, p.width::int4 AS width, p.height::int4 AS height, p.bytes AS bytes, 0 AS priority
    FROM book_pushed_covers p
    JOIN book_membership m ON m.owner_id = p.owner_id AND m.book_id = p.book_id AND m.state = 'active'
    WHERE p.owner_id = sqlc.arg('owner') AND p.book_id = sqlc.arg('book')
    UNION ALL
    SELECT bc.owner_id::text, bc.book_id::text, c.media_type, c.content_hash, c.width, c.height, c.bytes, 1
    FROM book_covers bc
    JOIN book_membership m ON m.owner_id = bc.owner_id AND m.book_id = bc.book_id AND m.state = 'active'
    JOIN catalog_entry_covers c
      ON c.owner_id = bc.owner_id
     AND c.connection_id = bc.selected_connection_id
     AND c.entry_identifier = bc.selected_source_identifier
     AND c.state = 'available'
    WHERE bc.owner_id = sqlc.arg('owner') AND bc.book_id = sqlc.arg('book')
      AND NOT EXISTS (SELECT 1 FROM book_push_provenance pp WHERE pp.owner_id = bc.owner_id AND pp.book_id = bc.book_id)
) AS covers
ORDER BY priority
LIMIT 1;

-- name: UpsertBookPushedCover :exec
-- A pushed cover replaces the Book's earlier one.
INSERT INTO book_pushed_covers (owner_id, book_id, media_type, width, height, content_hash, bytes, updated_at)
VALUES (sqlc.arg('owner'), sqlc.arg('book'), sqlc.arg('media_type'), sqlc.arg('width'), sqlc.arg('height'), sqlc.arg('content_hash'), sqlc.arg('bytes'), now())
ON CONFLICT (owner_id, book_id) DO UPDATE
SET media_type = EXCLUDED.media_type, width = EXCLUDED.width, height = EXCLUDED.height,
    content_hash = EXCLUDED.content_hash, bytes = EXCLUDED.bytes, updated_at = now();

-- name: SelectBookCoversFromEntry :exec
-- First success selects (ADR 0077): every Book aliasing the entry selects it
-- once its image is available, unless it already selects an available image.
-- A selection whose entry has no image yet gives way to an available one.
-- A pushed Book is skipped: pushes alone own its cover (ADR 0144).
INSERT INTO book_covers (owner_id, book_id, selected_connection_id, selected_source_identifier, updated_at)
SELECT a.owner_id, a.book_id, a.connection_id, a.value, now()
FROM book_aliases AS a
JOIN catalog_entry_covers AS c
  ON c.owner_id = a.owner_id AND c.connection_id = a.connection_id AND c.entry_identifier = a.value AND c.state = 'available'
WHERE a.owner_id = sqlc.arg('owner')
  AND a.connection_id = sqlc.arg('connection')
  AND a.namespace = 'source_identifier'
  AND a.value = sqlc.arg('entry_identifier')
  AND NOT EXISTS (
    SELECT 1 FROM book_push_provenance AS p
    WHERE p.owner_id = a.owner_id AND p.book_id = a.book_id
  )
ON CONFLICT (owner_id, book_id) DO UPDATE
SET selected_connection_id = EXCLUDED.selected_connection_id,
    selected_source_identifier = EXCLUDED.selected_source_identifier,
    updated_at = now()
WHERE NOT EXISTS (
    SELECT 1
    FROM catalog_entry_covers AS current
    WHERE current.owner_id = book_covers.owner_id
      AND current.connection_id = book_covers.selected_connection_id
      AND current.entry_identifier = book_covers.selected_source_identifier
      AND current.state = 'available'
);

-- name: DemoteBookCoversForAbsentEntries :many
-- Explicit absence (ADR 0077): the entry is in the index but advertises no
-- image, so every Book that selected it gives the selection up.
DELETE FROM book_covers AS bc
USING catalogue_entries AS e
WHERE bc.owner_id = sqlc.arg('owner')
  AND bc.selected_connection_id = sqlc.arg('connection')
  AND e.connection_id = bc.selected_connection_id
  AND e.entry_identifier = bc.selected_source_identifier
  AND e.cover_href = ''
RETURNING bc.book_id::text AS book_id;

-- name: SelectFallbackBookCovers :exec
-- Another alias with an available image becomes the demoted Books' fallback.
INSERT INTO book_covers (owner_id, book_id, selected_connection_id, selected_source_identifier, updated_at)
SELECT DISTINCT ON (a.owner_id, a.book_id) a.owner_id, a.book_id, c.connection_id, c.entry_identifier, now()
FROM book_aliases AS a
JOIN catalog_entry_covers AS c
  ON c.owner_id = a.owner_id AND c.connection_id = a.connection_id AND c.entry_identifier = a.value AND c.state = 'available'
WHERE a.owner_id = sqlc.arg('owner')
  AND a.book_id = ANY (sqlc.arg('book_ids')::uuid[])
  AND a.namespace = 'source_identifier'
  AND NOT EXISTS (SELECT 1 FROM book_push_provenance AS p WHERE p.owner_id = a.owner_id AND p.book_id = a.book_id)
  AND NOT EXISTS (
      SELECT 1
      FROM catalogue_entries AS e
      WHERE e.connection_id = c.connection_id AND e.entry_identifier = c.entry_identifier AND e.cover_href = ''
  )
ORDER BY a.owner_id, a.book_id, a.created_at, a.id
ON CONFLICT (owner_id, book_id) DO NOTHING;

-- Reading Journey and Primary Goal queries. Current analysis eligibility comes
-- from the current_analysis_identity view so the identity chain is not
-- duplicated in application SQL.

-- name: GetCurrentReadingBookID :one
SELECT book_id::text
FROM primary_goals
WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language');

-- name: BookIsCurrentReading :one
-- Remove refuses the Book a reading is on. A Book can be current in more than
-- one study language, so this deliberately ignores the language.
SELECT EXISTS (
    SELECT 1 FROM primary_goals g
    WHERE g.owner_id = sqlc.arg('owner') AND g.book_id = sqlc.arg('book')
);

-- name: GetCurrentReadingForUpdate :one
SELECT g.owner_id::text, g.language, g.book_id::text, g.created_at, g.updated_at
FROM primary_goals g
WHERE g.owner_id = sqlc.arg('owner') AND g.language = sqlc.arg('language')
FOR UPDATE OF g;

-- name: DeleteCurrentReading :exec
DELETE FROM primary_goals
WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language');

-- name: InsertReadingCompletion :exec
-- Finish appends one completion with no snapshot and no vocabulary counts
-- (ADR 0136 §4). Every Finish is a new row, so a Book can be completed again.
INSERT INTO reading_history(owner_id, language, book_id, completed_at)
VALUES (sqlc.arg('owner'), sqlc.arg('language'), sqlc.arg('book'), sqlc.arg('completed_at'));

-- name: GetPreviouslyReadImport :one
SELECT owner_id::text, language, book_id::text, completed_at,
       COALESCE(goal_snapshot_id::text, '')::text AS goal_snapshot_id,
       snapshot_vocabulary_count, eligible_vocabulary_count,
       graduated_vocabulary_count, already_known_vocabulary_count, completion_source
FROM reading_history
WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book')
  AND completion_source = 'previously_read_import'
ORDER BY completed_at DESC, completion_id DESC
LIMIT 1;

-- name: InsertPreviouslyReadImport :one
INSERT INTO reading_history(
    owner_id, language, book_id, completed_at, goal_snapshot_id,
    snapshot_vocabulary_count, eligible_vocabulary_count,
    graduated_vocabulary_count, already_known_vocabulary_count, completion_source
)
SELECT sqlc.arg('owner'), b.language_tag, b.id, sqlc.arg('completed_at'), NULL,
       0, 0, 0, 0, 'previously_read_import'
FROM books b
JOIN book_membership m ON m.owner_id = b.owner_id AND m.book_id = b.id AND m.state = 'active'
WHERE b.owner_id = sqlc.arg('owner') AND b.id = sqlc.arg('book')
  AND b.language_state = 'chosen'
  AND NOT EXISTS (
      SELECT 1 FROM reading_history h WHERE h.owner_id = b.owner_id AND h.book_id = b.id
  )
ON CONFLICT DO NOTHING
RETURNING owner_id::text, language, book_id::text, completed_at,
          COALESCE(goal_snapshot_id::text, '')::text AS goal_snapshot_id,
          snapshot_vocabulary_count, eligible_vocabulary_count,
          graduated_vocabulary_count, already_known_vocabulary_count, completion_source;


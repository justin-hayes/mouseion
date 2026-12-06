-- Reading feed queries (ADR 0144). Every read is owner-scoped.

-- name: GetCurrentLibraryFile :one
-- The Book's current Library file, joined to its metadata for the download
-- filename. Only a Book the feed lists has a row: a Book in Reading with a
-- current Library file. A modern Book's file comes from a push; a Classical
-- Book is served only when its current file is generated (spec #3392). The
-- feed's labels come from the reading state projection, not from SQL.
SELECT lf.sha256, b.title, COALESCE(b.author, '')::text AS author
  FROM library_files lf
  JOIN books b ON b.owner_id = lf.owner_id AND b.id = lf.book_id
  JOIN book_membership m ON m.owner_id = b.owner_id AND m.book_id = b.id AND m.state = 'active'
 WHERE lf.owner_id = sqlc.arg('owner') AND lf.book_id = sqlc.arg('book') AND lf.state = 'current'
   AND (NOT EXISTS (SELECT 1 FROM book_reading_units bru WHERE bru.owner_id = b.owner_id AND bru.book_id = b.id)
        OR lf.provenance = 'generated');

-- name: ListReadingFeedBooks :many
-- Every Book in Reading with a current Library file, newest join first,
-- whatever its bucket. A Book joins the feed when the later of its membership
-- activation (its creation when it was never activated) and its current file's
-- becoming current (its receipt, for a file without that time) happened.
-- Classical Books (those with a reading unit) are listed only when their
-- current Library file is generated (spec #3392). The feed labels each Book from
-- the reading state projection, so this query reads no reading state and orders
-- by nothing but the join.
SELECT b.id::text AS book_id, b.title, COALESCE(b.author, '')::text AS author,
       COALESCE(b.language_tag, '')::text AS language_tag,
       GREATEST(COALESCE(m.activated_at, m.created_at), COALESCE(lf.became_current_at, lf.received_at))::timestamptz AS joined_at,
       lf.size_bytes,
       (COALESCE(bcs.state, 'none') = 'available')::bool AS has_cover
  FROM books b
  JOIN book_membership m ON m.owner_id = b.owner_id AND m.book_id = b.id AND m.state = 'active'
  JOIN library_files lf ON lf.owner_id = b.owner_id AND lf.book_id = b.id AND lf.state = 'current'
  LEFT JOIN book_cover_states bcs ON bcs.owner_id = b.owner_id AND bcs.book_id = b.id
 WHERE b.owner_id = sqlc.arg('owner')
   AND (NOT EXISTS (SELECT 1 FROM book_reading_units bru WHERE bru.owner_id = b.owner_id AND bru.book_id = b.id)
        OR lf.provenance = 'generated')
 ORDER BY joined_at DESC, b.id DESC
 LIMIT sqlc.arg('limit') OFFSET sqlc.arg('offset');

-- Reading feed queries (ADR 0144). Every read is owner-scoped.

-- name: GetCurrentLibraryFile :one
-- The Book's current Library file, joined to its metadata for the download
-- filename. Only a Book either feed lists has a row: a To Read Book (a Current
-- reading or a To Read disposition) or a Read Book (with reading history,
-- which includes a Previously read assertion), in Reading, not Classical.
SELECT lf.sha256, b.title, COALESCE(b.author, '')::text AS author
  FROM library_files lf
  JOIN books b ON b.owner_id = lf.owner_id AND b.id = lf.book_id
  JOIN book_membership m ON m.owner_id = b.owner_id AND m.book_id = b.id AND m.state = 'active'
  JOIN book_dispositions d ON d.owner_id = b.owner_id AND d.book_id = b.id
 WHERE lf.owner_id = sqlc.arg('owner') AND lf.book_id = sqlc.arg('book') AND lf.state = 'current'
   AND (d.disposition = 'to_read'
        OR EXISTS (SELECT 1 FROM primary_goals g WHERE g.owner_id = b.owner_id AND g.book_id = b.id)
        OR EXISTS (SELECT 1 FROM reading_history h WHERE h.owner_id = b.owner_id AND h.book_id = b.id))
   AND NOT EXISTS (SELECT 1 FROM book_reading_units bru WHERE bru.owner_id = b.owner_id AND bru.book_id = b.id);

-- name: ListToReadFeedBooks :many
-- To Read Books with a current Library file, Current readings first ordered by
-- language, then Reading's title order. Classical Books (those with a reading
-- unit) are left out. The caller classifies To Read as the domain does: a
-- Current reading, or a persisted To Read disposition.
SELECT b.id::text AS book_id, b.title, COALESCE(b.author, '')::text AS author,
       COALESCE(b.language_tag, '')::text AS language_tag,
       lf.received_at, lf.size_bytes,
       (COALESCE(bcs.state, 'none') = 'available')::bool AS has_cover
  FROM books b
  JOIN book_membership m ON m.owner_id = b.owner_id AND m.book_id = b.id AND m.state = 'active'
  JOIN library_files lf ON lf.owner_id = b.owner_id AND lf.book_id = b.id AND lf.state = 'current'
  JOIN book_dispositions d ON d.owner_id = b.owner_id AND d.book_id = b.id
  LEFT JOIN book_cover_states bcs ON bcs.owner_id = b.owner_id AND bcs.book_id = b.id
  LEFT JOIN LATERAL (
        SELECT min(g.language) AS language FROM primary_goals g
         WHERE g.owner_id = b.owner_id AND g.book_id = b.id
       ) cur ON true
 WHERE b.owner_id = sqlc.arg('owner')
   AND (cur.language IS NOT NULL OR d.disposition = 'to_read')
   AND NOT EXISTS (SELECT 1 FROM book_reading_units bru WHERE bru.owner_id = b.owner_id AND bru.book_id = b.id)
 ORDER BY (cur.language IS NULL), cur.language, lower(b.title), b.title, b.id
 LIMIT sqlc.arg('limit') OFFSET sqlc.arg('offset');

-- name: ListReadFeedBooks :many
-- Read Books with a current Library file in Reading's title order: not a
-- Current reading, not To Read, with reading history (which includes a
-- Previously read assertion). Classical Books (those with a reading unit) are
-- left out.
SELECT b.id::text AS book_id, b.title, COALESCE(b.author, '')::text AS author,
       COALESCE(b.language_tag, '')::text AS language_tag,
       lf.received_at, lf.size_bytes,
       (COALESCE(bcs.state, 'none') = 'available')::bool AS has_cover
  FROM books b
  JOIN book_membership m ON m.owner_id = b.owner_id AND m.book_id = b.id AND m.state = 'active'
  JOIN library_files lf ON lf.owner_id = b.owner_id AND lf.book_id = b.id AND lf.state = 'current'
  JOIN book_dispositions d ON d.owner_id = b.owner_id AND d.book_id = b.id
  LEFT JOIN book_cover_states bcs ON bcs.owner_id = b.owner_id AND bcs.book_id = b.id
 WHERE b.owner_id = sqlc.arg('owner')
   AND d.disposition <> 'to_read'
   AND NOT EXISTS (SELECT 1 FROM primary_goals g WHERE g.owner_id = b.owner_id AND g.book_id = b.id)
   AND EXISTS (SELECT 1 FROM reading_history h WHERE h.owner_id = b.owner_id AND h.book_id = b.id)
   AND NOT EXISTS (SELECT 1 FROM book_reading_units bru WHERE bru.owner_id = b.owner_id AND bru.book_id = b.id)
 ORDER BY lower(b.title), b.title, b.id
 LIMIT sqlc.arg('limit') OFFSET sqlc.arg('offset');

-- name: ListReadingFeedBooks :many
-- Every Book in Reading with a current Library file that is To Read, a Current
-- reading in any language, or Read (with reading history), newest join first.
-- A Book joins the feed when the later of its membership activation (its
-- creation when it was never activated) and its current file's becoming
-- current (its receipt, for a file without that time) happened. Classical
-- Books (those with a reading unit) and Books with no disposition are left
-- out. status is Currently reading when the Book is a Current reading in any
-- language, else To Read when its disposition is To Read, else Read; it orders
-- nothing.
SELECT b.id::text AS book_id, b.title, COALESCE(b.author, '')::text AS author,
       COALESCE(b.language_tag, '')::text AS language_tag,
       GREATEST(COALESCE(m.activated_at, m.created_at), COALESCE(lf.became_current_at, lf.received_at))::timestamptz AS joined_at,
       lf.size_bytes,
       (CASE WHEN EXISTS (SELECT 1 FROM primary_goals pg WHERE pg.owner_id = b.owner_id AND pg.book_id = b.id)
             THEN 'Currently reading'
             WHEN d.disposition = 'to_read' THEN 'To Read'
             ELSE 'Read' END)::text AS status,
       (COALESCE(bcs.state, 'none') = 'available')::bool AS has_cover
  FROM books b
  JOIN book_membership m ON m.owner_id = b.owner_id AND m.book_id = b.id AND m.state = 'active'
  JOIN library_files lf ON lf.owner_id = b.owner_id AND lf.book_id = b.id AND lf.state = 'current'
  JOIN book_dispositions d ON d.owner_id = b.owner_id AND d.book_id = b.id
  LEFT JOIN book_cover_states bcs ON bcs.owner_id = b.owner_id AND bcs.book_id = b.id
 WHERE b.owner_id = sqlc.arg('owner')
   AND (d.disposition = 'to_read'
        OR EXISTS (SELECT 1 FROM primary_goals g WHERE g.owner_id = b.owner_id AND g.book_id = b.id)
        OR EXISTS (SELECT 1 FROM reading_history h WHERE h.owner_id = b.owner_id AND h.book_id = b.id))
   AND NOT EXISTS (SELECT 1 FROM book_reading_units bru WHERE bru.owner_id = b.owner_id AND bru.book_id = b.id)
 ORDER BY joined_at DESC, b.id DESC
 LIMIT sqlc.arg('limit') OFFSET sqlc.arg('offset');

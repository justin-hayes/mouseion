-- name: InsertManualPositionReport :execrows
-- Records a manual Position report for a Book still in the owner's Reading. A
-- Book outside Reading inserts nothing.
INSERT INTO reading_position_reports (owner_id, book_id, source, fraction, page, page_count, recorded_at)
SELECT d.owner_id, d.book_id, 'manual', sqlc.arg('fraction')::float8, sqlc.narg('page')::integer, sqlc.narg('page_count')::integer, sqlc.arg('recorded_at')::timestamptz
FROM book_dispositions d
JOIN book_membership m ON m.owner_id = d.owner_id AND m.book_id = d.book_id AND m.state = 'active'
WHERE d.owner_id = sqlc.arg('owner')::uuid AND d.book_id = sqlc.arg('book')::uuid;

-- name: GetLatestPositionReport :one
-- The Book's Reading position: its latest report by recorded time, the later
-- insertion winning a tie.
SELECT fraction, source, page, page_count, recorded_at
FROM reading_position_reports
WHERE owner_id = sqlc.arg('owner')::uuid AND book_id = sqlc.arg('book')::uuid
ORDER BY recorded_at DESC, id DESC
LIMIT 1;

-- name: LockLatestPositionReport :one
-- The Book's latest report, locked so a concurrent push cannot replace the
-- same one; the push path reads it to decide whether to replace it.
SELECT id, source, COALESCE(device_id::text, '')::text AS device_id, recorded_at
FROM reading_position_reports
WHERE owner_id = sqlc.arg('owner')::uuid AND book_id = sqlc.arg('book')::uuid
ORDER BY recorded_at DESC, id DESC
LIMIT 1
FOR UPDATE;

-- name: DeletePositionReport :execrows
-- Deletes one progress_sync report of the owner's Book, the replaced latest
-- report of a thinned push. A manual report is never deleted here.
DELETE FROM reading_position_reports
WHERE id = sqlc.arg('id')::bigint
  AND owner_id = sqlc.arg('owner')::uuid
  AND book_id = sqlc.arg('book')::uuid
  AND source = 'progress_sync';

-- name: DeleteLatestManualPositionReport :execrows
-- Withdraws the Book's latest Position report when it is manual, in one
-- statement so a concurrent entry cannot make it delete an older report.
DELETE FROM reading_position_reports
WHERE id = (
    SELECT l.id FROM reading_position_reports l
    WHERE l.owner_id = sqlc.arg('owner')::uuid AND l.book_id = sqlc.arg('book')::uuid
    ORDER BY l.recorded_at DESC, l.id DESC
    LIMIT 1
) AND source = 'manual';

-- name: BookInOwnersReading :one
SELECT EXISTS (
    SELECT 1
    FROM book_dispositions d
    JOIN book_membership m ON m.owner_id = d.owner_id AND m.book_id = d.book_id AND m.state = 'active'
    WHERE d.owner_id = sqlc.arg('owner')::uuid AND d.book_id = sqlc.arg('book')::uuid
);

-- name: InsertStatisticsPositionReport :exec
-- Records the Reading day's statistics Position report of the Book, from the
-- Device that sent the day's last Page visit.
INSERT INTO reading_position_reports (owner_id, book_id, source, fraction, recorded_at, device_id, document_digest, reading_day)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('book')::uuid, 'statistics', sqlc.arg('fraction')::float8, sqlc.arg('recorded_at')::timestamptz,
        sqlc.arg('device')::uuid, sqlc.arg('document'), sqlc.arg('reading_day')::date);

-- name: DeleteStatisticsPositionReport :exec
-- Deletes the Book's statistics report of the digest for the Reading day, the
-- one a fuller day's visits replace.
DELETE FROM reading_position_reports
WHERE owner_id = sqlc.arg('owner')::uuid
  AND book_id = sqlc.arg('book')::uuid
  AND document_digest = sqlc.arg('document')
  AND reading_day = sqlc.arg('reading_day')::date
  AND source = 'statistics';

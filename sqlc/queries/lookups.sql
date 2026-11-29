-- Lookups (ADR 0143, spec #2882): the log of dictionary lookups the KOReader
-- plugin sends, keyed by Document digest. Every query is scoped to the owner.

-- name: InsertLookup :execrows
-- Stores one Lookup. The same owner, digest, word and looked-up time is a
-- duplicate and stores nothing, so zero rows affected means a duplicate.
INSERT INTO lookups (owner_id, document_digest, device_id, word, selection, context_before, context_after, looked_up_at, received_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('document'), sqlc.arg('device')::uuid, sqlc.arg('word'), sqlc.arg('selection'),
        sqlc.arg('context_before'), sqlc.arg('context_after'), sqlc.arg('looked_up_at'), sqlc.arg('received_at'))
ON CONFLICT (owner_id, document_digest, word, looked_up_at) DO NOTHING;

-- name: ListBookLookups :many
-- The Lookups of the Book's linked digests with the sending Device's name,
-- newest first. The caller asks for one row more than a page to know whether
-- another page follows.
SELECT l.document_digest, l.word, l.selection, l.context_before, l.context_after, l.looked_up_at, d.name AS device_name
  FROM lookups l
  JOIN document_links k ON k.owner_id = l.owner_id AND k.document_digest = l.document_digest
  JOIN devices d ON d.owner_id = l.owner_id AND d.id = l.device_id
 WHERE l.owner_id = sqlc.arg('owner')::uuid
   AND k.book_id = sqlc.arg('book')::uuid
 ORDER BY l.looked_up_at DESC, l.id
 LIMIT sqlc.arg('row_limit')::int
OFFSET sqlc.arg('row_offset')::int;

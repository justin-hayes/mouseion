-- Highlights (#2895, ADR 0143): the passages the KOReader plugin sends, keyed by
-- Document digest. Every query is scoped to the owner.

-- name: UpsertHighlight :exec
-- Stores one Highlight. The same owner, digest and key replaces the stored one,
-- so a Highlight sent again is idempotent and an edit replaces every field,
-- including the sending Device (the last applied wins).
INSERT INTO highlights (owner_id, document_digest, key, device_id, created_at, updated_at, pos0, pos1, text, text_edited, note, chapter, drawer, color, received_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('document'), sqlc.arg('key'), sqlc.arg('device')::uuid, sqlc.arg('created_at'), sqlc.arg('updated_at'),
        sqlc.arg('pos0'), sqlc.arg('pos1'), sqlc.arg('text'), sqlc.arg('text_edited'), sqlc.arg('note'), sqlc.arg('chapter'),
        sqlc.arg('drawer'), sqlc.arg('color'), sqlc.arg('received_at'))
ON CONFLICT (owner_id, document_digest, key) DO UPDATE
   SET device_id = EXCLUDED.device_id, created_at = EXCLUDED.created_at, updated_at = EXCLUDED.updated_at,
       pos0 = EXCLUDED.pos0, pos1 = EXCLUDED.pos1, text = EXCLUDED.text, text_edited = EXCLUDED.text_edited,
       note = EXCLUDED.note, chapter = EXCLUDED.chapter, drawer = EXCLUDED.drawer, color = EXCLUDED.color,
       received_at = EXCLUDED.received_at;

-- name: DeleteHighlight :execrows
-- Removes one Highlight of the owner's by digest and key; none stored removes
-- nothing.
DELETE FROM highlights
 WHERE owner_id = sqlc.arg('owner')::uuid AND document_digest = sqlc.arg('document') AND key = sqlc.arg('key');

-- name: ListBookHighlights :many
-- The Highlights of the Book's linked digests with the sending Device's name.
-- The caller orders them by the fragment of pos0, which SQL does not parse.
SELECT h.document_digest, h.key, h.created_at, h.updated_at, h.pos0, h.pos1, h.text, h.text_edited,
       h.note, h.chapter, h.drawer, h.color, d.name AS device_name
  FROM highlights h
  JOIN document_links k ON k.owner_id = h.owner_id AND k.document_digest = h.document_digest
  JOIN devices d ON d.owner_id = h.owner_id AND d.id = h.device_id
 WHERE h.owner_id = sqlc.arg('owner')::uuid
   AND k.book_id = sqlc.arg('book')::uuid;

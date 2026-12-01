-- Read spans (#3093, spec #3091, ADR 0152): what the KOReader plugin showed
-- the learner, keyed by Document digest. Every query is scoped to the owner.

-- name: InsertReadSpan :execrows
-- Stores one Read span. The same owner, Device, digest, start time and start
-- xpointer is a duplicate and stores nothing, so zero rows affected means a
-- duplicate.
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds, received_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('document'), sqlc.arg('device')::uuid, sqlc.arg('start_xpointer'), sqlc.arg('end_xpointer'),
        sqlc.arg('started_at'), sqlc.arg('duration_seconds')::int, sqlc.arg('received_at'))
ON CONFLICT (owner_id, device_id, document_digest, started_at, start_xpointer) DO NOTHING;

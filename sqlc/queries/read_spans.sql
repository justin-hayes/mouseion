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

-- name: DevicesWithPageVisitsWithoutReadSpans :many
-- The owner's Devices that sent Page visits in the window but no Read span in
-- it: a plugin older than the one that records spans, so the Devices page asks
-- for an update (ADR 0152). Measured by when the server received each send, so
-- a statistics backfill from an old plugin counts as recent activity.
SELECT DISTINCT p.device_id::text AS device_id
  FROM page_visits p
 WHERE p.owner_id = sqlc.arg('owner')::uuid
   AND p.received_at >= sqlc.arg('since')::timestamptz
   AND NOT EXISTS (
       SELECT 1
         FROM read_spans s
        WHERE s.owner_id = p.owner_id
          AND s.device_id = p.device_id
          AND s.received_at >= sqlc.arg('since')::timestamptz);

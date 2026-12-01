-- Book status reports (#3111, spec #3109, ADR 0153): the status KOReader keeps
-- for a Book on a Device, keyed by Document digest. Every query is scoped to
-- the owner.

-- name: InsertBookStatusReport :execrows
-- Stores one Book status report. The same owner, Device, digest, status, status
-- date and observed time is a duplicate and stores nothing, so zero rows
-- affected means a duplicate.
INSERT INTO book_status_reports (owner_id, device_id, document_digest, status, status_date, observed_at, backfill, received_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('device')::uuid, sqlc.arg('document'), sqlc.arg('status'), sqlc.arg('status_date')::date,
        sqlc.arg('observed_at'), sqlc.arg('backfill'), sqlc.arg('received_at'))
ON CONFLICT (owner_id, device_id, document_digest, status, status_date, observed_at) DO NOTHING;

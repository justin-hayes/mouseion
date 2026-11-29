-- Plugin-only documents (#2887, spec #2882, ADR 0143). The KOReader plugin
-- registers the documents of its Lookups batches, so a kosync_documents row can
-- exist for a document nothing pushed progress for: the push fields (progress,
-- percentage, device, device_id, pushed_at) become optional. device_ref stays
-- required; a plugin-only row records the Mouseion Device that registered it.
--
-- A row is either pushed or plugin-only, never half-pushed: the push fields are
-- all null or all set. The existing checks pass on null, so each push field
-- keeps its bounds when set.
--
-- Structural DDL only, no data backfill. Forward-only in production (ADR 0038,
-- ADR 0070).
ALTER TABLE public.kosync_documents
    ALTER COLUMN progress DROP NOT NULL,
    ALTER COLUMN percentage DROP NOT NULL,
    ALTER COLUMN device DROP NOT NULL,
    ALTER COLUMN device_id DROP NOT NULL,
    ALTER COLUMN pushed_at DROP NOT NULL,
    ADD CONSTRAINT kosync_documents_push_check CHECK (
        (progress IS NULL) = (percentage IS NULL)
        AND (progress IS NULL) = (device IS NULL)
        AND (progress IS NULL) = (device_id IS NULL)
        AND (progress IS NULL) = (pushed_at IS NULL));

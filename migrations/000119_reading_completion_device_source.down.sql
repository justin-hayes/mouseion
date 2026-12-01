-- Dropping these columns discards the Device, digest and report provenance of
-- every Device completion, so the down migration is not assumed safe for
-- destructive production rollback. The completions themselves stay.
--
-- Re-narrowing completion_source to the two older values fails while any Device
-- completion exists: delete those rows by hand before rolling back if the
-- history may be lost.
DROP INDEX IF EXISTS public.reading_history_status_report_identity_idx;

ALTER TABLE public.reading_history
    DROP CONSTRAINT IF EXISTS reading_history_device_provenance_check,
    DROP CONSTRAINT IF EXISTS reading_history_document_digest_check,
    DROP CONSTRAINT IF EXISTS reading_history_status_report_fkey,
    DROP CONSTRAINT IF EXISTS reading_history_device_fkey,
    DROP COLUMN IF EXISTS status_report_id,
    DROP COLUMN IF EXISTS document_digest,
    DROP COLUMN IF EXISTS device_id;

ALTER TABLE public.reading_history
    DROP CONSTRAINT reading_history_completion_source_check,
    ADD CONSTRAINT reading_history_completion_source_check
        CHECK (completion_source IN ('primary_goal', 'previously_read_import'));

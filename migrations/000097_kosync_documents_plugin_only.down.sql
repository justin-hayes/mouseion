-- Not assumed safe for production rollback (ADR 0038). A plugin-only row holds
-- no push, so it cannot satisfy the restored NOT NULL columns and is deleted;
-- the plugin registers it again with its next Lookups batch. A dismissal on such
-- a row is lost with it.
DELETE FROM public.kosync_documents WHERE pushed_at IS NULL;

ALTER TABLE public.kosync_documents
    DROP CONSTRAINT kosync_documents_push_check,
    ALTER COLUMN progress SET NOT NULL,
    ALTER COLUMN percentage SET NOT NULL,
    ALTER COLUMN device SET NOT NULL,
    ALTER COLUMN device_id SET NOT NULL,
    ALTER COLUMN pushed_at SET NOT NULL;

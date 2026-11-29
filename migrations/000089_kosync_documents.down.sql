-- Dropping the table discards every stored push and any dismissal of an
-- Unlinked document, so the down migration is not assumed safe for destructive
-- production rollback.
DROP TABLE IF EXISTS public.kosync_documents;
ALTER TABLE public.devices DROP CONSTRAINT IF EXISTS devices_owner_id_id_key;

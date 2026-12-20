-- Development convenience only (ADR 0038, ADR 0070; ADR 0205 §5). This drops
-- public.library_files.main_text_confirmed_at, discarding every recorded
-- confirmation time; the Library file rows stay in place and read as if no
-- confirmation was ever recorded. The prior values are not restored.
--
-- Forward-only in production. A production rollback restores the pre-migration
-- backup instead, never relies on this down migration.
ALTER TABLE public.library_files
    DROP COLUMN IF EXISTS main_text_confirmed_at;

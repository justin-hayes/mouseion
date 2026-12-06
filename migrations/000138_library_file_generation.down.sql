-- Development convenience only, not a supported production rollback (ADR 0038).
--
-- Restoring the pushed-only shape cannot keep generated rows, because a
-- generated row has no Calibre library and the old column is NOT NULL. Drop
-- them first; their bytes on the Library file volume are left in place.
DELETE FROM public.library_files WHERE provenance = 'generated'::text;

ALTER TABLE public.library_files
    DROP CONSTRAINT library_files_generator_version_nonempty_check,
    DROP CONSTRAINT library_files_generator_version_check,
    DROP CONSTRAINT library_files_calibre_library_check,
    DROP CONSTRAINT library_files_provenance_check,
    ALTER COLUMN calibre_library_id SET NOT NULL,
    DROP COLUMN generator_version,
    DROP COLUMN provenance;

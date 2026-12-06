-- Development convenience only, not a supported production rollback (ADR 0038).
--
-- The marker is derived from the current row only, so dropping it loses only
-- the Book detail notice; every Library file row stays.
ALTER TABLE public.library_files
    DROP CONSTRAINT library_files_replaced_previous_check,
    DROP COLUMN replaced_previous;

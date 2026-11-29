-- Dropping the table discards every issued Calibre library credential; a
-- learner would have to add their Calibre libraries again, so the down
-- migration is not assumed safe for destructive production rollback.
DROP TABLE IF EXISTS public.calibre_libraries;

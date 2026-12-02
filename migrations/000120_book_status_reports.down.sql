-- Dropping the Book status reports discards every status a Device reported, so
-- the down migration is not assumed safe for destructive production rollback.
DROP TABLE IF EXISTS public.book_status_reports;

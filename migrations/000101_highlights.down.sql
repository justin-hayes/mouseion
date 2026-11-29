-- Dropping the table discards every stored Highlight, so the down migration is
-- not assumed safe for destructive production rollback.
DROP TABLE IF EXISTS public.highlights;

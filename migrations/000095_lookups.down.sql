-- Dropping the table discards every stored Lookup, so the down migration is not
-- assumed safe for destructive production rollback.
DROP TABLE IF EXISTS public.lookups;

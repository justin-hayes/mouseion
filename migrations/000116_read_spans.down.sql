-- Dropping the table discards every stored Read span, so the down migration is
-- not assumed safe for destructive production rollback.
DROP TABLE IF EXISTS public.read_spans;

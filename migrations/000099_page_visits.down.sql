-- Dropping the tables discards every stored Page visit and statistics document,
-- so the down migration is not assumed safe for destructive production rollback.
DROP TABLE IF EXISTS public.statistics_documents;
DROP TABLE IF EXISTS public.page_visits;

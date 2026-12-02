-- Book reading state is the projection (ADR 0153): the stored disposition and
-- the Current reading role are retired, so nothing reads or writes them. The
-- rows are intentionally discarded per spec #3119; they have no reader and no
-- replacement. Recovery is only from a database backup taken before this
-- migration. The down script recreates both tables empty (AGENTS.md, ADR 0038,
-- ADR 0070), so it restores the schema, not the data.
DROP TABLE public.book_dispositions;
DROP TABLE public.primary_goals;

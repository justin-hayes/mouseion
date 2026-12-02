-- Book reading state is the projection (ADR 0153): the stored disposition and
-- the Current reading role are retired, so nothing reads or writes them.
DROP TABLE public.book_dispositions;
DROP TABLE public.primary_goals;

-- Forward-only in production (ADR 0038, ADR 0070). The down migration is a
-- development convenience, not a supported production rollback: it discards
-- every Boost.
DROP TABLE public.study_boost_item;
DROP TABLE public.study_boost;

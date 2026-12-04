-- Boosts are retired (ADR 0156, spec #3274): every Boost is intentionally
-- discarded with no archive, and nothing reads or writes the tables. Study
-- progress, Study material, Learned meanings and Discards are untouched.
-- Recovery is only from a database backup taken before this migration. The
-- down script recreates both tables empty, a development convenience and not a
-- supported destructive production rollback (AGENTS.md, ADR 0038, ADR 0070).
DROP TABLE public.study_boost_item;
DROP TABLE public.study_boost;

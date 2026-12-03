-- Forward-only in production (ADR 0038, ADR 0070). The down migration is a
-- development convenience, not a supported production rollback.
ALTER TABLE public.study_report DROP COLUMN previous_meaning_refreshed_at;

ALTER TABLE public.study_progress DROP COLUMN meaning_refreshed_at;

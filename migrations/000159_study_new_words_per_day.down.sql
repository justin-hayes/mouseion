-- Forward-only in production (ADR 0038, ADR 0070). The down migration is a
-- development convenience, not a supported production rollback.
ALTER TABLE public.study_language_setting
    DROP CONSTRAINT study_language_setting_new_words_per_day_check,
    DROP COLUMN new_words_per_day;

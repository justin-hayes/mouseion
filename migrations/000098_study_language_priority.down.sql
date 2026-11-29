ALTER TABLE public.study_language_setting
    DROP CONSTRAINT study_language_setting_priority_position_check,
    DROP COLUMN priority_position;

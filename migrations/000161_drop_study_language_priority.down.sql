-- Development convenience only (ADR 0038, ADR 0070). This re-adds the nullable
-- priority_position column and its check constraint at the shape migration 98
-- added them. The stored positions are not restored: every row's priority is
-- NULL.
--
-- Forward-only in production. A production rollback restores the pre-migration
-- backup instead.
ALTER TABLE public.study_language_setting
    ADD COLUMN priority_position integer,
    ADD CONSTRAINT study_language_setting_priority_position_check CHECK ((priority_position IS NULL OR priority_position > 0));

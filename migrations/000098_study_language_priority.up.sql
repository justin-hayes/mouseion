-- Study priority per study language (ADR 0145, spec #2964). The learner orders
-- their study languages with Move up and Move down on the Study overview; the
-- order is a nullable position on the language's study_language_setting row.
-- Null means not placed. Positions are relative: gaps are allowed and the order
-- is by position, with ties broken by language name.
--
-- A row created only to hold a position has the status Acquiring, which is what
-- no row means. Priority only orders; nothing else reads it. Pausing never
-- rewrites a position, so un-pausing returns a language to its place.
--
-- Additive structural DDL only: one nullable column, no backfill. Forward-only
-- in production (ADR 0038, ADR 0070).
ALTER TABLE public.study_language_setting
    ADD COLUMN priority_position integer,
    ADD CONSTRAINT study_language_setting_priority_position_check CHECK ((priority_position IS NULL OR priority_position > 0));

-- Development convenience only (ADR 0038, ADR 0070; ADR 0204 §5). This
-- re-adds public.study_day_plan.no_new_words_today as
-- boolean DEFAULT false NOT NULL at its 000158 shape. The prior flag values
-- are not restored: every existing row reads false and a row inserted without
-- the column reads false.
--
-- Forward-only in production. A production rollback restores the pre-migration
-- backup instead, never relies on this down migration.
ALTER TABLE public.study_day_plan ADD COLUMN no_new_words_today boolean DEFAULT false NOT NULL;

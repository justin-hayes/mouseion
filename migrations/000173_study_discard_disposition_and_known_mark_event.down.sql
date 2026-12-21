-- Forward-only in production (ADR 0038, ADR 0070). The down migration is a
-- development convenience, not a supported production rollback.
--
-- Development policy for data the feature created: a Marked known row has no
-- meaning before 173 and would read as a Discard once the disposition column
-- is gone, so it is deleted (the word is no longer held), and a Daily plan
-- entry a mark removed keeps its tombstone with the closest earlier reason,
-- 'discarded', so the restored removal-reason check accepts it.
DELETE FROM public.study_discard WHERE disposition = 'marked_known';
UPDATE public.study_day_plan_item SET removed_reason = 'discarded' WHERE removed_reason = 'marked_known';
DROP TABLE public.study_known_mark_event;
ALTER TABLE public.study_day_plan_item
    DROP CONSTRAINT study_day_plan_item_removed_reason_check,
    ADD CONSTRAINT study_day_plan_item_removed_reason_check CHECK (removed_reason IS NULL OR removed_reason = ANY (ARRAY['discarded'::text, 'held'::text, 'withdrawn'::text, 'reintroduced'::text, 'ineligible'::text, 'setting'::text, 'status'::text]));
ALTER TABLE public.study_discard
    DROP CONSTRAINT study_discard_marked_known_word_check,
    DROP CONSTRAINT study_discard_disposition_check,
    DROP COLUMN disposition_at,
    DROP COLUMN disposition;

-- Forward-only in production (ADR 0038, ADR 0070). The down migration is a
-- development convenience, not a supported production rollback. A Discard
-- that replaced a Marked known row stays a Discard: the mark it replaced is
-- not restored.
ALTER TABLE public.study_discard
    DROP CONSTRAINT study_discard_replaced_mark_check,
    DROP COLUMN replaced_mark_at;
ALTER TABLE public.study_known_mark_event
    DROP CONSTRAINT study_known_mark_event_progress_check,
    DROP COLUMN progress_introduced_at,
    DROP COLUMN progress_material_id,
    DROP COLUMN prior_disposition_at,
    DROP COLUMN removed_plan_item_ids;

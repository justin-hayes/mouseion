-- Forward-only in production (ADR 0038, ADR 0070). The down migration is a
-- development convenience, not a supported production rollback.
ALTER TABLE public.study_review_log
    DROP CONSTRAINT study_review_log_context_check,
    DROP CONSTRAINT study_review_log_context_kind_check,
    DROP CONSTRAINT study_review_log_context_fkey,
    DROP COLUMN review_context_id,
    DROP COLUMN context_kind;

DROP TABLE public.study_review_context;

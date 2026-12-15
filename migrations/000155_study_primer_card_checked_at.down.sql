-- The development convenience rollback of 000155 (ADR 0038, ADR 0070). It
-- discards which Checklist pages were confirmed; production rollback is
-- forward-only.
ALTER TABLE public.study_primer_card
    DROP COLUMN checked_at;

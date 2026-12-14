-- The development convenience rollback of 000151 (ADR 0038, ADR 0070). It
-- discards which span each Primer session covered; production rollback is
-- forward-only.
ALTER TABLE public.study_primer_batch
    DROP COLUMN span;

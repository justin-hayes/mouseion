-- The development convenience rollback of 000154 (ADR 0038, ADR 0070). It
-- discards which Primer cards were turned; production rollback is forward-only.
ALTER TABLE public.study_primer_card
    DROP COLUMN revealed_at;

-- The development convenience rollback of 000147 (ADR 0038, ADR 0070). It
-- drops both Primer tables; production rollback is forward-only.
DROP TABLE public.study_primer_card;
DROP TABLE public.study_primer_batch;

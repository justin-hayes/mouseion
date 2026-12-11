-- The development convenience rollback of 000149 (ADR 0038, ADR 0070). It
-- drops the Not yet answers, so every word the learner answered Not yet returns
-- to Screening; production rollback is forward-only.
DROP TABLE public.study_screening_not_yet;

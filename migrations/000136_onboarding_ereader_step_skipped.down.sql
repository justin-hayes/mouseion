-- Development convenience only; not a supported production rollback (ADR 0038,
-- ADR 0070). Dropping the column loses which learners skipped the onboarding
-- e-reader step, so the step shows again for each of them.
ALTER TABLE public.users
    DROP COLUMN ereader_step_skipped_at;

-- Development convenience only; not a supported production rollback (ADR 0038,
-- ADR 0070). Dropping the column loses what each waiting item was tried against,
-- so waiting items are planned again on every plan as they were before #3314.
ALTER TABLE public.study_material
    DROP COLUMN reading_evidence_fingerprint;

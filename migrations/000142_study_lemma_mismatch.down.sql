-- Development convenience only; not a supported production rollback (ADR 0038,
-- ADR 0070). Dropping the table loses which sentences the provider rejected, so
-- such a sentence may be sent to the provider once more.
DROP TABLE public.study_lemma_mismatch;

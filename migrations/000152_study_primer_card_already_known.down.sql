-- The development convenience rollback of 000152 (ADR 0038, ADR 0070).
-- Re-narrowing study_primer_card's first-answer check fails while any
-- already-known answer exists: clear those rows by hand before rolling back if
-- the answers may be lost. Production rollback is forward-only.
ALTER TABLE public.study_primer_card
    DROP CONSTRAINT study_primer_card_first_answer_check,
    ADD CONSTRAINT study_primer_card_first_answer_check
        CHECK (first_answer IS NULL OR first_answer = ANY (ARRAY['again'::text, 'got-it'::text]));

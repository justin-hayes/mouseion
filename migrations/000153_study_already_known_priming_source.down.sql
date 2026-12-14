-- The development convenience rollback of 000153 (ADR 0038, ADR 0070).
-- Re-narrowing study_already_known_event's source check fails while any priming
-- event exists: delete those rows by hand before rolling back if their history
-- may be lost. Production rollback is forward-only.
ALTER TABLE public.study_already_known_event
    DROP CONSTRAINT study_already_known_event_source_check,
    ADD CONSTRAINT study_already_known_event_source_check
        CHECK (source IN ('introduction', 'backfill', 'screening'));

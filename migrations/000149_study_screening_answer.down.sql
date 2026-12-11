-- The development convenience rollback of 000149 (ADR 0038, ADR 0070).
-- Re-narrowing study_already_known_event's source check fails while any
-- screening event exists: delete those rows by hand before rolling back if the
-- screened history may be lost. Production rollback is forward-only.
ALTER TABLE public.study_already_known_event
    DROP CONSTRAINT study_already_known_event_source_check,
    ADD CONSTRAINT study_already_known_event_source_check
        CHECK (source IN ('introduction', 'backfill'));

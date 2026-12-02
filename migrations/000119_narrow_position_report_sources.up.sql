-- Narrow Position reports to Device sources (spec #3085, ticket #3089; ADR
-- 0151).
--
-- A Reading position now comes only from Devices, so the database refuses a
-- report the learner typed and no longer stores the printed-page place a
-- manual report carried. The source CHECK keeps the two surviving sources'
-- conditions from 000102 apart from their page clause, since the page columns
-- go with the manual branch; it keeps the Document digest guard and the
-- progress-length guard.
--
-- Structural DDL only, with no backfill: #3088 deleted the stored manual
-- reports, so no row names a source the narrowed CHECK refuses, and a
-- progress_sync or statistics row never held a page. Forward-only in
-- production (ADR 0038, ADR 0070).
--
-- Rollout: this runs at server startup, in the same pass as 000118, before the
-- new binary serves traffic. No old binary may be running while it does: after
-- this migration it could not read the dropped columns, and a manual report it
-- wrote between 000118 and this migration makes the new CHECK fail its
-- validation of existing rows. That failure is loud: adding the constraint
-- validates every existing row and raises, so golang-migrate leaves the version
-- dirty rather than accepting the row. Stop the old server, then start the new
-- one.
ALTER TABLE public.reading_position_reports
    DROP CONSTRAINT reading_position_reports_source_check;

ALTER TABLE public.reading_position_reports
    ADD CONSTRAINT reading_position_reports_source_check CHECK (
        (source = 'progress_sync'
            AND device_id IS NOT NULL
            AND document_digest IS NOT NULL
            AND document_digest ~ '^[A-Za-z0-9_]{1,64}$'
            AND progress IS NOT NULL AND progress <> '' AND octet_length(progress) <= 4096
            AND reading_day IS NULL)
        OR (source = 'statistics'
            AND device_id IS NOT NULL
            AND document_digest IS NOT NULL
            AND document_digest ~ '^[A-Za-z0-9_]{1,64}$'
            AND progress IS NULL
            AND reading_day IS NOT NULL)
    );

ALTER TABLE public.reading_position_reports
    DROP CONSTRAINT reading_position_reports_page_check;

ALTER TABLE public.reading_position_reports
    DROP COLUMN page,
    DROP COLUMN page_count;

-- Statistics Position reports (#2917, spec #2909, ADR 0143). The last Page
-- visit of a Reading day in the statistics a Device sent places the learner in
-- a linked Book, so a Book read on a Device that never pushes progress still
-- has a Reading position. Such a report has source 'statistics'.
--
-- A statistics report keeps the Device that sent the day's last visit and the
-- Document digest, as a progress_sync report does, and the Reading day it
-- stands for: one report is kept per Book, digest and Reading day, and later
-- visits of the day replace it. It carries no progress string and no page,
-- since the page is the page of KOReader's layout, not a page of the Book.
-- reading_day is the Berlin calendar date the Reading day began on (the Study
-- day), set exactly when the source is 'statistics'.
--
-- Structural DDL only, no data backfill: a digest already linked gets its
-- reports from its next batch of visits. Forward-only in production (ADR 0038,
-- ADR 0070).
ALTER TABLE public.reading_position_reports
    DROP CONSTRAINT reading_position_reports_source_check,
    ADD COLUMN reading_day date,
    ADD CONSTRAINT reading_position_reports_source_check CHECK (
        (source = 'manual'
            AND device_id IS NULL AND document_digest IS NULL AND progress IS NULL AND reading_day IS NULL)
        OR (source = 'progress_sync'
            AND device_id IS NOT NULL
            AND document_digest IS NOT NULL
            AND document_digest ~ '^[A-Za-z0-9_]{1,64}$'
            AND progress IS NOT NULL AND progress <> '' AND octet_length(progress) <= 4096
            AND page IS NULL AND reading_day IS NULL)
        OR (source = 'statistics'
            AND device_id IS NOT NULL
            AND document_digest IS NOT NULL
            AND document_digest ~ '^[A-Za-z0-9_]{1,64}$'
            AND progress IS NULL
            AND page IS NULL
            AND reading_day IS NOT NULL)
    );
CREATE UNIQUE INDEX reading_position_reports_statistics_day_key
    ON public.reading_position_reports (owner_id, book_id, document_digest, reading_day)
    WHERE source = 'statistics';

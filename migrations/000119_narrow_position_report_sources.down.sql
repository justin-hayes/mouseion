-- Reverse 000119 structurally, but restore no data (ADR 0038): the printed-page
-- place is gone with the manual source, and every restored page and page_count
-- is NULL. This is not a production rollback; recovery from a mistaken
-- migration is by restoring a pre-migration backup and rerunning the forward
-- migration after the cause is corrected.
ALTER TABLE public.reading_position_reports
    ADD COLUMN page integer,
    ADD COLUMN page_count integer,
    ADD CONSTRAINT reading_position_reports_page_check CHECK (
        (page IS NULL AND page_count IS NULL)
        OR (page IS NOT NULL AND page_count IS NOT NULL AND page_count >= 1 AND page >= 0 AND page <= page_count)
    );

ALTER TABLE public.reading_position_reports
    DROP CONSTRAINT reading_position_reports_source_check;

ALTER TABLE public.reading_position_reports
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

DROP INDEX public.reading_position_reports_statistics_day_key;
DELETE FROM public.reading_position_reports WHERE source = 'statistics';
ALTER TABLE public.reading_position_reports
    DROP CONSTRAINT reading_position_reports_source_check,
    DROP COLUMN reading_day,
    ADD CONSTRAINT reading_position_reports_source_check CHECK (
        (source = 'manual'
            AND device_id IS NULL AND document_digest IS NULL AND progress IS NULL)
        OR (source = 'progress_sync'
            AND device_id IS NOT NULL
            AND document_digest ~ '^[A-Za-z0-9_]{1,64}$'
            AND progress IS NOT NULL AND progress <> '' AND octet_length(progress) <= 4096
            AND page IS NULL)
    );

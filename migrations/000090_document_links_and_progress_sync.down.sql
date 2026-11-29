ALTER TABLE public.reading_position_reports
    DROP CONSTRAINT reading_position_reports_source_check,
    DROP CONSTRAINT reading_position_reports_device_fkey,
    DROP COLUMN progress,
    DROP COLUMN document_digest,
    DROP COLUMN device_id;
DELETE FROM public.reading_position_reports WHERE source <> 'manual';
ALTER TABLE public.reading_position_reports
    ADD CONSTRAINT reading_position_reports_source_check CHECK (source = 'manual');
DROP TABLE public.document_links;

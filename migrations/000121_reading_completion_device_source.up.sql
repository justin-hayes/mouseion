-- Reading completions gain a Device source (#3112, spec #3109, ADR 0153). A
-- Finished Book status on a Device records a completion with the same effects
-- Finish has today, so the completion records which Device finished the Book,
-- which Document digest it reported and which Book status report produced it.
-- A withdrawal in a later ticket finds the Device's completion by that
-- provenance; no other completion is ever deleted.
--
-- device_id is the Mouseion Device that sent the report. Revoking a Device
-- keeps its completion, so the reference has no ON DELETE action and outlives
-- revocation; it is owner-scoped through devices_owner_id_id_key (000089).
-- status_report_id refers to the kept-forever report, so deleting a report can
-- never delete history either.
--
-- A completion carries the provenance of its source: a Device completion has a
-- Device, digest and report, and a completion Finish or a Previously read
-- assertion recorded has none. One report records at most one completion, which
-- the unique index enforces; a Book reread and finished again is a second
-- report and so a second completion, since completions have no per-Book
-- identity (000082).
--
-- Structural DDL only, no data backfill. Forward-only in production (ADR 0038,
-- ADR 0070).
ALTER TABLE public.reading_history
    DROP CONSTRAINT reading_history_completion_source_check,
    ADD CONSTRAINT reading_history_completion_source_check
        CHECK (completion_source IN ('primary_goal', 'previously_read_import', 'device'));

ALTER TABLE public.reading_history
    ADD COLUMN device_id uuid,
    ADD COLUMN document_digest text,
    ADD COLUMN status_report_id uuid,
    ADD CONSTRAINT reading_history_device_provenance_check CHECK (
        (completion_source = 'device'
            AND device_id IS NOT NULL
            AND document_digest IS NOT NULL
            AND status_report_id IS NOT NULL)
        OR (completion_source <> 'device'
            AND device_id IS NULL
            AND document_digest IS NULL
            AND status_report_id IS NULL)
    ),
    ADD CONSTRAINT reading_history_document_digest_check
        CHECK (document_digest IS NULL OR document_digest ~ '^[A-Za-z0-9_]{1,64}$'),
    ADD CONSTRAINT reading_history_device_fkey
        FOREIGN KEY (owner_id, device_id) REFERENCES public.devices(owner_id, id),
    ADD CONSTRAINT reading_history_status_report_fkey
        FOREIGN KEY (status_report_id) REFERENCES public.book_status_reports(id);

CREATE UNIQUE INDEX reading_history_status_report_identity_idx
    ON public.reading_history(status_report_id);

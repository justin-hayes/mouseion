-- Document links and progress-sync Position reports (#2875, spec #2873,
-- ADR 0143). A Document link joins a learner's Document digest, the partial MD5
-- KOReader names a file by, to one of their Books, so progress KOReader pushes
-- for the digest reaches that Book. The link is automatic when exactly one of
-- the learner's Books carries the digest, or confirmed when the learner made or
-- accepted it. One digest links to at most one Book per learner; one Book can
-- hold several digests, one for each file on a device.
--
-- A pushed progress becomes a Position report with source 'progress_sync'. It
-- keeps the Device that pushed it, the Document digest and KOReader's progress
-- string, and exactly the progress_sync reports carry them. The Device stays
-- referenced after it is revoked (revocation keeps the row), and the reference
-- is owner-scoped through devices_owner_id_id_key (000089). A progress_sync
-- report has no page: KOReader's position is a fraction and an opaque string.
--
-- Structural DDL only, no data backfill. Forward-only in production (ADR 0038,
-- ADR 0070).
CREATE TABLE public.document_links (
    owner_id uuid NOT NULL,
    document_digest text NOT NULL,
    book_id uuid NOT NULL,
    how text NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT document_links_pkey PRIMARY KEY (owner_id, document_digest),
    CONSTRAINT document_links_owner_book_fkey FOREIGN KEY (owner_id, book_id) REFERENCES public.books(owner_id, id) ON DELETE CASCADE,
    CONSTRAINT document_links_digest_check CHECK (document_digest ~ '^[A-Za-z0-9_]{1,64}$'),
    CONSTRAINT document_links_how_check CHECK (how IN ('automatic', 'confirmed'))
);
CREATE INDEX document_links_book_idx ON public.document_links (owner_id, book_id);

ALTER TABLE public.reading_position_reports
    DROP CONSTRAINT reading_position_reports_source_check,
    ADD COLUMN device_id uuid,
    ADD COLUMN document_digest text,
    ADD COLUMN progress text,
    ADD CONSTRAINT reading_position_reports_device_fkey FOREIGN KEY (owner_id, device_id) REFERENCES public.devices(owner_id, id),
    ADD CONSTRAINT reading_position_reports_source_check CHECK (
        (source = 'manual'
            AND device_id IS NULL AND document_digest IS NULL AND progress IS NULL)
        OR (source = 'progress_sync'
            AND device_id IS NOT NULL
            AND document_digest ~ '^[A-Za-z0-9_]{1,64}$'
            AND progress IS NOT NULL AND progress <> '' AND octet_length(progress) <= 4096
            AND page IS NULL)
    );

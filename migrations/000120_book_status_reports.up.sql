-- Book status reports (#3111, spec #3109, ADR 0153). The status KOReader keeps
-- for a Book on a Device, as the plugin reports it: one row per report, kept
-- under the learner's Document digest, not a Book, so a Book's reports are
-- those of its linked digests and linking or unlinking moves no data. A resent
-- status is not a second report, which the unique key enforces on owner,
-- Device, digest, status, status date and observed time.
--
-- status is KOReader's reading, abandoned or complete. status_date is the
-- calendar date the status last changed, from KOReader's sidecar. observed_at
-- is when the plugin saw the change and received_at is the server time.
-- backfill marks a report from the plugin's first-run sweep of every Book's
-- status.
--
-- applied_at is when the server applied the report to the Book its digest was
-- linked to: a Finished report recorded a completion, a Reading or On hold
-- report withdrew one, or the report had nothing to change. A report stored
-- while its digest was unlinked is not applied; linking applies the reports
-- that never were, and a report is applied at most once, so relinking cannot
-- replay one.
--
-- device_id is the Mouseion Device that sent the report. Revoking a Device
-- keeps its row, so the reference has no ON DELETE action and outlives
-- revocation; it is owner-scoped through devices_owner_id_id_key (000089).
--
-- Book status reports are kept indefinitely: unlinking, removing a Book from
-- Reading and revoking a Device keep them.
--
-- Structural DDL only, no data backfill. Forward-only in production (ADR 0038,
-- ADR 0070).
CREATE TABLE public.book_status_reports (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    device_id uuid NOT NULL,
    document_digest text NOT NULL,
    status text NOT NULL,
    status_date date NOT NULL,
    observed_at timestamptz NOT NULL,
    backfill boolean DEFAULT false NOT NULL,
    received_at timestamptz DEFAULT now() NOT NULL,
    applied_at timestamptz,
    CONSTRAINT book_status_reports_pkey PRIMARY KEY (id),
    CONSTRAINT book_status_reports_event_key UNIQUE (owner_id, device_id, document_digest, status, status_date, observed_at),
    CONSTRAINT book_status_reports_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT book_status_reports_device_fkey FOREIGN KEY (owner_id, device_id) REFERENCES public.devices(owner_id, id),
    CONSTRAINT book_status_reports_digest_check CHECK (document_digest ~ '^[A-Za-z0-9_]{1,64}$'),
    CONSTRAINT book_status_reports_status_check CHECK (status IN ('reading', 'abandoned', 'complete'))
);
CREATE INDEX book_status_reports_owner_digest_idx ON public.book_status_reports (owner_id, document_digest, observed_at);

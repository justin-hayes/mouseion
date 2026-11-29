-- Kosync documents (#2874, spec #2873, ADR 0143). One row per learner and
-- Document digest holds the last progress KOReader pushed for it, so a second
-- device reads the position the first one left. A push is last write wins;
-- title, authors and filename are the latest non-empty metadata KOReader sent
-- ('' until one arrives). dismissed_at is written later, when the learner
-- dismisses the Unlinked document.
--
-- device_ref is the Mouseion Device that pushed. Revoking a Device keeps its
-- row, so the reference outlives revocation; devices gains UNIQUE (owner_id, id)
-- so the reference is owner-scoped like the repo's other composite keys.
--
-- Structural DDL only, no data backfill. Forward-only in production (ADR 0038,
-- ADR 0070).
ALTER TABLE public.devices
    ADD CONSTRAINT devices_owner_id_id_key UNIQUE (owner_id, id);

CREATE TABLE public.kosync_documents (
    owner_id uuid NOT NULL,
    document_digest text NOT NULL,
    progress text NOT NULL,
    percentage double precision NOT NULL,
    device text NOT NULL,
    device_id text NOT NULL,
    device_ref uuid NOT NULL,
    pushed_at timestamptz NOT NULL,
    title text DEFAULT '' NOT NULL,
    authors text DEFAULT '' NOT NULL,
    filename text DEFAULT '' NOT NULL,
    dismissed_at timestamptz,
    CONSTRAINT kosync_documents_pkey PRIMARY KEY (owner_id, document_digest),
    CONSTRAINT kosync_documents_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT kosync_documents_device_fkey FOREIGN KEY (owner_id, device_ref) REFERENCES public.devices(owner_id, id),
    CONSTRAINT kosync_documents_document_check CHECK (document_digest ~ '^[A-Za-z0-9_]{1,64}$'),
    CONSTRAINT kosync_documents_progress_check CHECK (progress <> '' AND octet_length(progress) <= 4096),
    CONSTRAINT kosync_documents_percentage_check CHECK (percentage >= 0 AND percentage <= 1),
    CONSTRAINT kosync_documents_device_check CHECK (device <> '' AND octet_length(device) <= 256),
    CONSTRAINT kosync_documents_device_id_check CHECK (device_id <> '' AND octet_length(device_id) <= 256),
    CONSTRAINT kosync_documents_metadata_check CHECK (octet_length(title) <= 1024 AND octet_length(authors) <= 1024 AND octet_length(filename) <= 1024)
);

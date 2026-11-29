-- Page visits (#2910, spec #2908, ADR 0143). The statistics the KOReader plugin
-- sends: one row per stay on a page, kept under the learner's Document digest,
-- not a Book, so a Book's Reading time is that of its linked digests and
-- linking or unlinking moves no data. A resent batch is not a second visit,
-- which the unique key enforces on owner, digest, page and start.
--
-- device_id is the Mouseion Device that sent the visit. Revoking a Device keeps
-- its row, so the reference has no ON DELETE action and outlives revocation; it
-- is owner-scoped through devices_owner_id_id_key (000089). total_pages is the
-- page count of the layout when the page was read. duration_seconds is how long
-- the reader stayed. received_at is the server time.
--
-- statistics_documents holds what KOReader's statistics know about a document:
-- its title, authors, language and page count, unique on owner, digest, title
-- and authors as KOReader's own book table is. last_seen_at is the server time
-- of the latest batch that named it.
--
-- Structural DDL only, no data backfill. Forward-only in production (ADR 0038,
-- ADR 0070).
CREATE TABLE public.page_visits (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    document_digest text NOT NULL,
    device_id uuid NOT NULL,
    page integer NOT NULL,
    total_pages integer NOT NULL,
    started_at timestamptz NOT NULL,
    duration_seconds integer NOT NULL,
    received_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT page_visits_pkey PRIMARY KEY (id),
    CONSTRAINT page_visits_event_key UNIQUE (owner_id, document_digest, page, started_at),
    CONSTRAINT page_visits_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT page_visits_device_fkey FOREIGN KEY (owner_id, device_id) REFERENCES public.devices(owner_id, id),
    CONSTRAINT page_visits_digest_check CHECK (document_digest ~ '^[A-Za-z0-9_]{1,64}$'),
    CONSTRAINT page_visits_page_check CHECK (total_pages >= 1 AND page >= 1 AND page <= total_pages),
    CONSTRAINT page_visits_duration_check CHECK (duration_seconds >= 1)
);
CREATE INDEX page_visits_owner_digest_idx ON public.page_visits (owner_id, document_digest, started_at);

CREATE TABLE public.statistics_documents (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    document_digest text NOT NULL,
    title text DEFAULT '' NOT NULL,
    authors text DEFAULT '' NOT NULL,
    language text DEFAULT '' NOT NULL,
    pages integer DEFAULT 0 NOT NULL,
    last_seen_at timestamptz NOT NULL,
    CONSTRAINT statistics_documents_pkey PRIMARY KEY (id),
    CONSTRAINT statistics_documents_key UNIQUE (owner_id, document_digest, title, authors),
    CONSTRAINT statistics_documents_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT statistics_documents_digest_check CHECK (document_digest ~ '^[A-Za-z0-9_]{1,64}$'),
    CONSTRAINT statistics_documents_pages_check CHECK (pages >= 0)
);

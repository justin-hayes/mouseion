-- Read spans (#3093, spec #3091, ADR 0152). What the KOReader plugin showed
-- the learner: one row per stretch of a document's text, kept under the
-- learner's Document digest, not a Book, so a Book's Read spans are those of
-- its linked digests and linking or unlinking moves no data. A resent batch is
-- not a second span, which the unique key enforces on owner, Device, digest,
-- start time and start xpointer.
--
-- start_xpointer and end_xpointer are crengine xpointers that begin with a
-- DocFragment step. duration_seconds is how long the text was on screen, from
-- 1 to 120. received_at is the server time.
--
-- device_id is the Mouseion Device that sent the span. Revoking a Device keeps
-- its row, so the reference has no ON DELETE action and outlives revocation; it
-- is owner-scoped through devices_owner_id_id_key (000089).
--
-- Read spans are kept indefinitely: unlinking, removing a Book from Reading and
-- revoking a Device keep them.
--
-- Structural DDL only, no data backfill. Forward-only in production (ADR 0038,
-- ADR 0070).
CREATE TABLE public.read_spans (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    document_digest text NOT NULL,
    device_id uuid NOT NULL,
    start_xpointer text NOT NULL,
    end_xpointer text NOT NULL,
    started_at timestamptz NOT NULL,
    duration_seconds integer NOT NULL,
    received_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT read_spans_pkey PRIMARY KEY (id),
    CONSTRAINT read_spans_event_key UNIQUE (owner_id, device_id, document_digest, started_at, start_xpointer),
    CONSTRAINT read_spans_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT read_spans_device_fkey FOREIGN KEY (owner_id, device_id) REFERENCES public.devices(owner_id, id),
    CONSTRAINT read_spans_digest_check CHECK (document_digest ~ '^[A-Za-z0-9_]{1,64}$'),
    CONSTRAINT read_spans_duration_check CHECK (duration_seconds >= 1 AND duration_seconds <= 120)
);
CREATE INDEX read_spans_owner_digest_idx ON public.read_spans (owner_id, document_digest, started_at);

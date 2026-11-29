-- Highlights (#2897, spec #2895, ADR 0143). The passages the learner marks in
-- an EPUB in KOReader, which the plugin sends: one row per Highlight, kept under
-- the learner's Document digest, not a Book, so a Book's Highlights are those of
-- its linked digests and linking or unlinking moves no data. A Highlight is a
-- signal only; it changes nothing in Study.
--
-- key is KOReader's own identifier for the annotation (its datetime, as sent),
-- unique within a digest, so sending a Highlight again replaces it. pos0 and
-- pos1 are the xpointers that bound the passage. text_edited is true when the
-- learner edited the selected text. note, chapter, drawer and color are ''
-- when the plugin sent none.
--
-- device_id is the Mouseion Device that sent the Highlight. Revoking a Device
-- keeps its row, so the reference has no ON DELETE action and outlives
-- revocation; it is owner-scoped through devices_owner_id_id_key (000089).
-- received_at is the server time of the latest send.
--
-- Structural DDL only, no data backfill. Forward-only in production (ADR 0038,
-- ADR 0070).
CREATE TABLE public.highlights (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    document_digest text NOT NULL,
    key text NOT NULL,
    device_id uuid NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    pos0 text NOT NULL,
    pos1 text NOT NULL,
    text text DEFAULT '' NOT NULL,
    text_edited boolean DEFAULT false NOT NULL,
    note text DEFAULT '' NOT NULL,
    chapter text DEFAULT '' NOT NULL,
    drawer text DEFAULT '' NOT NULL,
    color text DEFAULT '' NOT NULL,
    received_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT highlights_pkey PRIMARY KEY (id),
    CONSTRAINT highlights_key_key UNIQUE (owner_id, document_digest, key),
    CONSTRAINT highlights_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT highlights_device_fkey FOREIGN KEY (owner_id, device_id) REFERENCES public.devices(owner_id, id),
    CONSTRAINT highlights_digest_check CHECK (document_digest ~ '^[A-Za-z0-9_]{1,64}$'),
    CONSTRAINT highlights_key_check CHECK (key <> '' AND octet_length(key) <= 256),
    CONSTRAINT highlights_range_check CHECK (pos0 <> '' AND pos1 <> '' AND octet_length(pos0) <= 8192 AND octet_length(pos1) <= 8192),
    CONSTRAINT highlights_text_check CHECK (octet_length(text) <= 65536 AND octet_length(note) <= 65536 AND octet_length(chapter) <= 4096 AND octet_length(drawer) <= 128 AND octet_length(color) <= 128)
);
CREATE INDEX highlights_owner_digest_idx ON public.highlights (owner_id, document_digest, created_at);

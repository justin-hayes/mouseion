-- Lookups (#2885, spec #2882, ADR 0143). The log of dictionary lookups the
-- KOReader plugin sends: one row per lookup event, kept under the learner's
-- Document digest, not a Book, so a Book's Lookups are those of its linked
-- digests and linking or unlinking moves no data. Looking a word up again is a
-- second row; a resent batch is not, which the unique key enforces on owner,
-- digest, word and looked-up time.
--
-- device_id is the Mouseion Device that sent the lookup. Revoking a Device keeps
-- its row, so the reference has no ON DELETE action and outlives revocation; it
-- is owner-scoped through devices_owner_id_id_key (000089). selection and the
-- contexts are '' when the plugin sent none. received_at is the server time.
--
-- Structural DDL only, no data backfill. Forward-only in production (ADR 0038,
-- ADR 0070).
CREATE TABLE public.lookups (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    document_digest text NOT NULL,
    device_id uuid NOT NULL,
    word text NOT NULL,
    selection text DEFAULT '' NOT NULL,
    context_before text DEFAULT '' NOT NULL,
    context_after text DEFAULT '' NOT NULL,
    looked_up_at timestamptz NOT NULL,
    received_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT lookups_pkey PRIMARY KEY (id),
    CONSTRAINT lookups_event_key UNIQUE (owner_id, document_digest, word, looked_up_at),
    CONSTRAINT lookups_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT lookups_device_fkey FOREIGN KEY (owner_id, device_id) REFERENCES public.devices(owner_id, id),
    CONSTRAINT lookups_digest_check CHECK (document_digest ~ '^[A-Za-z0-9_]{1,64}$'),
    CONSTRAINT lookups_word_check CHECK (word <> '' AND octet_length(word) <= 1024),
    CONSTRAINT lookups_text_check CHECK (octet_length(selection) <= 4096 AND octet_length(context_before) <= 8192 AND octet_length(context_after) <= 8192)
);
CREATE INDEX lookups_owner_digest_idx ON public.lookups (owner_id, document_digest, looked_up_at DESC);

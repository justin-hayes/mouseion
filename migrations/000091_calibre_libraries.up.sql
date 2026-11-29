-- Calibre libraries (#2937, ADR 0144). A Calibre library is a named credential
-- the learner issues for the Mouseion plugin in Calibre, so Calibre never holds
-- the account password. It is a separate credential kind from a Device
-- (000088): its own table and its own username space. username is unique
-- across the installation and key_hash is the SHA-256 of the MD5 hex key the
-- plugin sends; the generated password itself is never stored. last_push_at is
-- written by the push surface and revoked_at by revocation; both stay NULL
-- until then.
--
-- Additive structural DDL only: a new table, no change to an existing one and
-- no data backfill. Forward-only in production (ADR 0038, ADR 0070).
CREATE TABLE public.calibre_libraries (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    name text NOT NULL,
    username text NOT NULL,
    key_hash text NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    last_push_at timestamptz,
    revoked_at timestamptz,
    CONSTRAINT calibre_libraries_pkey PRIMARY KEY (id),
    CONSTRAINT calibre_libraries_username_key UNIQUE (username),
    CONSTRAINT calibre_libraries_name_check CHECK (name <> ''),
    CONSTRAINT calibre_libraries_username_check CHECK (username <> ''),
    CONSTRAINT calibre_libraries_key_hash_check CHECK (key_hash <> ''),
    CONSTRAINT calibre_libraries_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE
);
CREATE INDEX calibre_libraries_owner_idx ON public.calibre_libraries (owner_id, created_at);

-- Per-spine-file text ranges of a generated classical Library file (spec
-- #3392, ticket #3409).
--
-- The generator lays a unit's text out across one spine file per Constituent
-- book. Each row records one text spine file's half-open rune span into the
-- unit's full text, keyed by the file's actual zero-based package spine index:
-- the title page and imprint precede the text files, and the colophon follows
-- them. A later reader (#3395) maps a unit offset to the spine file that holds
-- it.
--
-- The rows belong to a generated Library file, so the foreign key names the
-- parent row and cascades with it. A Calibre-pushed Library file has no ranges,
-- and there is no backfill: a generated file is never regenerated in place, so
-- an older generated file keeps whatever ranges it was made with, including
-- none. The composite primary key makes one row per spine file, and the checks
-- keep every span well formed.
--
-- Structural DDL only. Owner: the release operator, through the normal startup
-- migration pass. Idempotency and retry: golang-migrate records the version, so
-- it runs once; it runs as one transaction, and a failure leaves the schema
-- unchanged apart from golang-migrate's dirty version. Forward-only in
-- production (ADR 0038, ADR 0070); the down migration drops the table.
CREATE TABLE public.library_file_text_ranges (
    library_file_id uuid NOT NULL,
    spine_index integer NOT NULL,
    start_offset bigint NOT NULL,
    end_offset bigint NOT NULL,
    CONSTRAINT library_file_text_ranges_pkey PRIMARY KEY (library_file_id, spine_index),
    CONSTRAINT library_file_text_ranges_library_file_fkey FOREIGN KEY (library_file_id) REFERENCES public.library_files(id) ON DELETE CASCADE,
    CONSTRAINT library_file_text_ranges_spine_index_check CHECK (spine_index >= 0),
    CONSTRAINT library_file_text_ranges_start_offset_check CHECK (start_offset >= 0),
    CONSTRAINT library_file_text_ranges_range_check CHECK (start_offset < end_offset)
);

-- Development convenience only; production rollback is the pre-migration
-- backup (ADR 0038, ADR 0070). The statements reverse migration 166's
-- structural change: restore the original data check, require bytes again and
-- drop the object reference. Because the original check requires non-empty
-- bytes, this fails once any cover row was written with only a reference (for
-- example a Calibre push after the upgrade); it cannot recover bytes that were
-- not stored. Rows written before the upgrade, and rows the backfill only
-- added a reference to, keep their bytes and reverse cleanly. A no-data-step
-- rollback to the previous release is safe only before the first new write
-- after the upgrade; after that restore the pre-migration backup. Objects
-- copied into the bucket are not deleted.
ALTER TABLE public.book_covers DROP CONSTRAINT book_covers_data_check;

ALTER TABLE public.book_covers ADD CONSTRAINT book_covers_data_check CHECK (
    octet_length(bytes) > 0
    AND btrim(media_type) <> ''::text
    AND width > 0
    AND height > 0
    AND btrim(content_hash) <> ''::text
);

ALTER TABLE public.book_covers ALTER COLUMN bytes SET NOT NULL;

ALTER TABLE public.book_covers DROP CONSTRAINT book_covers_bytes_object_key_check;

ALTER TABLE public.book_covers DROP COLUMN bytes_object_key;

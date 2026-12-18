-- Development convenience only; production rollback restores the pre-migration
-- database backup (ADR 0038, ADR 0070). The statements reverse migration 169's
-- structural change: restore a nullable bytes column and the nullable
-- bytes_object_key column with the 000166 key-format and relaxed data checks.
-- They cannot restore the inline image bytes migration 169 dropped: every
-- existing row keeps its object reference with bytes NULL. Forward-only in
-- production; take a database backup before upgrading. Objects in the bucket
-- are not deleted.
ALTER TABLE public.book_covers ADD COLUMN bytes bytea;

ALTER TABLE public.book_covers ALTER COLUMN bytes_object_key DROP NOT NULL;

ALTER TABLE public.book_covers DROP CONSTRAINT book_covers_data_check;

ALTER TABLE public.book_covers DROP CONSTRAINT book_covers_bytes_object_key_check;

ALTER TABLE public.book_covers ADD CONSTRAINT book_covers_bytes_object_key_check
    CHECK (bytes_object_key IS NULL OR bytes_object_key ~ '^covers/[0-9a-f]{64}$');

ALTER TABLE public.book_covers ADD CONSTRAINT book_covers_data_check CHECK (
    ((bytes IS NOT NULL AND octet_length(bytes) > 0)
        OR (bytes_object_key IS NOT NULL AND btrim(bytes_object_key) <> ''::text))
    AND (bytes_object_key IS NULL OR btrim(bytes_object_key) <> ''::text)
    AND btrim(media_type) <> ''::text
    AND width > 0
    AND height > 0
    AND btrim(content_hash) <> ''::text
);

-- The set of Document digests a content revision accepts (ADR 0149, ADR 0142).
-- Each row records one Document digest, KOReader's partial MD5 of a file whose
-- bytes the revision stands for: 32 lower-case hex digits. origin says where the
-- file came from: a Catalog file or a pushed Library file. A revision may hold
-- several digests, because an unchanged Library file joins the current revision
-- instead of creating one. A digest is recorded once per revision, so the unique
-- key makes a repeated record a no-op. The index serves the owner-scoped lookup
-- by digest.
--
-- Structural DDL only; the backfill of existing revisions is the next
-- migration. source_content_revisions.document_digest stays and is written as
-- before until a later migration retires it. The table is read by
-- the readers added with it (anchoring, document linking, ambiguity and
-- unlinked-document queries).
--
-- Rows are insert-only, enforced by a trigger. An UPDATE is always rejected. A
-- DELETE is rejected unless it runs inside another trigger (pg_trigger_depth()
-- above 1), which is how the foreign key's cascade from the revision (and so
-- from the source material) reaches this table; a direct DELETE runs at depth 1.
-- Forward-only in production (ADR 0038, ADR 0070);
-- the down migration drops the table.
CREATE TABLE public.source_content_revision_document_digests (
    owner_id uuid NOT NULL,
    revision_id uuid NOT NULL,
    document_digest text NOT NULL,
    origin text NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT source_content_revision_document_digests_pkey PRIMARY KEY (owner_id, revision_id, document_digest),
    CONSTRAINT source_content_revision_document_digests_digest_check CHECK (document_digest ~ '^[0-9a-f]{32}$'::text),
    CONSTRAINT source_content_revision_document_digests_origin_check CHECK (origin = ANY (ARRAY['catalog_file'::text, 'library_file'::text])),
    CONSTRAINT source_content_revision_document_digests_revision_fkey FOREIGN KEY (owner_id, revision_id) REFERENCES public.source_content_revisions(owner_id, revision_id) ON DELETE CASCADE
);

CREATE INDEX source_content_revision_document_digests_owner_digest_idx
    ON public.source_content_revision_document_digests (owner_id, document_digest);

CREATE FUNCTION public.reject_source_content_revision_document_digest_change() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF TG_OP = 'DELETE' AND pg_trigger_depth() > 1 THEN
  RETURN OLD;
 END IF;
 RAISE EXCEPTION 'source content revision document digests are insert-only';
END;
$$;

CREATE TRIGGER source_content_revision_document_digests_insert_only BEFORE UPDATE OR DELETE ON public.source_content_revision_document_digests
    FOR EACH ROW EXECUTE FUNCTION public.reject_source_content_revision_document_digest_change();

-- Copy selected Catalog-entry covers onto Books (ADR 0147 decisions 5 and 6,
-- spec #3020, ticket #3159). DATA ONLY: no table, column, constraint or index
-- changes (ADR 0038). "Data goes now, structure later": the Catalog-entry
-- cover table, the selection pointer and the view stay until a follow-up drops
-- them.
--
-- What it does, in this order, in one transaction:
--   1. Copies the image of every book_covers selection whose
--      catalog_entry_covers row is available into book_pushed_covers for the
--      same Book: media_type, width, height, content_hash and bytes. A Book
--      that never selected an entry, or whose selection is pending or
--      unavailable, gets no row; nothing can fetch those images, so those Books
--      show no cover exactly as they do now.
--   2. Skips Books with a book_push_provenance row (a pushed Book never reads a
--      Catalog-entry image, ADR 0144) and Books that already have a
--      book_pushed_covers row (a push wrote it; it is the cover the Book
--      shows).
--   3. Verifies the result and raises, rolling everything back, if any of it is
--      wrong.
--
-- What it keeps: every Book, its selection pointer, the Catalog-entry images,
-- every pushed cover, and every view that reads them. A copied row is the
-- Book's own cover from now on: a later push with a cover replaces it (the push
-- upsert targets the same primary key) and a push without a cover leaves it
-- (savePushedCover writes nothing for a missing cover). That last case is the
-- deliberate change: before this migration a pushed Book never showed a
-- Catalog cover, so its first push without a cover silently lost the cover it
-- had.
--
-- Ownership: the release operator, through the normal startup migration pass.
-- Expected impact: one INSERT ... SELECT over book_covers joined to
-- catalog_entry_covers, plus the subquery checks against book_push_provenance
-- and book_pushed_covers. Row locks only; no UPDATE or DELETE.
--
-- Idempotent and safe to retry. The eligibility test excludes a Book that
-- already has a book_pushed_covers row and the insert is ON CONFLICT DO
-- NOTHING, so a rerun copies nothing and changes nothing: it is one DO block in
-- one transaction, so a failed run leaves no partial change. golang-migrate
-- marks the version dirty when a migration fails and refuses to start until it
-- is cleared: fix the cause, force the version back to the one before 000124
-- (the highest migration below it, 000123; migrate force 123), and restart so
-- this migration runs again.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration restores nothing. The copied rows are derived data: the
-- selection and image they came from are still present until the structural
-- drop, so a rerun after clearing the dirty version recreates any row that was
-- lost. A backup taken before the release remains the only recovery for data
-- the later structural drop deletes.
DO $$
DECLARE
    selections_before bigint;
    covers_before bigint;
    eligible bigint;
    copied bigint;
    remaining bigint;
BEGIN
    SELECT count(*) INTO selections_before FROM public.book_covers;
    SELECT count(*) INTO covers_before FROM public.book_pushed_covers;

    SELECT count(*) INTO eligible
      FROM public.book_covers bc
      JOIN public.catalog_entry_covers sc
        ON sc.owner_id = bc.owner_id
       AND sc.connection_id = bc.selected_connection_id
       AND sc.entry_identifier = bc.selected_source_identifier
     WHERE sc.state = 'available'
       AND NOT EXISTS (SELECT 1 FROM public.book_push_provenance pp
                        WHERE pp.owner_id = bc.owner_id AND pp.book_id = bc.book_id)
       AND NOT EXISTS (SELECT 1 FROM public.book_pushed_covers pc
                        WHERE pc.owner_id = bc.owner_id AND pc.book_id = bc.book_id);

    INSERT INTO public.book_pushed_covers (owner_id, book_id, media_type, width, height, content_hash, bytes, updated_at)
    SELECT bc.owner_id, bc.book_id, sc.media_type, sc.width, sc.height, sc.content_hash, sc.bytes, now()
      FROM public.book_covers bc
      JOIN public.catalog_entry_covers sc
        ON sc.owner_id = bc.owner_id
       AND sc.connection_id = bc.selected_connection_id
       AND sc.entry_identifier = bc.selected_source_identifier
     WHERE sc.state = 'available'
       AND NOT EXISTS (SELECT 1 FROM public.book_push_provenance pp
                        WHERE pp.owner_id = bc.owner_id AND pp.book_id = bc.book_id)
       AND NOT EXISTS (SELECT 1 FROM public.book_pushed_covers pc
                        WHERE pc.owner_id = bc.owner_id AND pc.book_id = bc.book_id)
    ON CONFLICT (owner_id, book_id) DO NOTHING;
    GET DIAGNOSTICS copied = ROW_COUNT;

    IF copied <> eligible THEN
        RAISE EXCEPTION 'migration 124: copied % Book covers from % eligible selections', copied, eligible;
    END IF;
    -- The final state, independent of the counts above: every available
    -- selection of a never-pushed Book now has a Book cover row.
    SELECT count(*) INTO remaining
      FROM public.book_covers bc
      JOIN public.catalog_entry_covers sc
        ON sc.owner_id = bc.owner_id
       AND sc.connection_id = bc.selected_connection_id
       AND sc.entry_identifier = bc.selected_source_identifier
     WHERE sc.state = 'available'
       AND NOT EXISTS (SELECT 1 FROM public.book_push_provenance pp
                        WHERE pp.owner_id = bc.owner_id AND pp.book_id = bc.book_id)
       AND NOT EXISTS (SELECT 1 FROM public.book_pushed_covers pc
                        WHERE pc.owner_id = bc.owner_id AND pc.book_id = bc.book_id);
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 124: % available selections of never-pushed Books still have no Book cover', remaining;
    END IF;
    SELECT count(*) INTO remaining FROM public.book_pushed_covers;
    IF remaining <> covers_before + eligible THEN
        RAISE EXCEPTION 'migration 124: book_pushed_covers went from % to %, expected %',
            covers_before, remaining, covers_before + eligible;
    END IF;
    SELECT count(*) INTO remaining FROM public.book_covers;
    IF remaining <> selections_before THEN
        RAISE EXCEPTION 'migration 124: book_covers changed from % to % rows', selections_before, remaining;
    END IF;

    RAISE NOTICE 'migration 124: % of % selected Catalog covers copied to their Books',
        copied, eligible;
END
$$;

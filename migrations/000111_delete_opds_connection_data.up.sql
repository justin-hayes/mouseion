-- Delete OPDS catalog connection data (ADR 0147 decisions 3, 5 and 6, spec
-- #3011, ticket #3018). DATA ONLY: no table, column, constraint or index
-- changes (ADR 0038). "Data goes now, structure later": the tables, columns and
-- the catalog_entry alias type stay until a follow-up drops them.
--
-- What it does, in this order, in one transaction:
--   1. Settles every preparation failure that names a connection. A Book with
--      no push provenance (no book_push_provenance row) has its failure
--      converted into the entry-stage failure a Book gets when no Library file
--      can be pushed for it (stage 'entry', code 'catalog_entry_missing', no
--      connection and no entry identifier), which the app presents as "push
--      the book from Calibre"; failed_at is kept. A pushed Book already has its
--      file, so push guidance would be wrong for it (ticket #3014: a pushed
--      Book's preparation failures are unchanged) and the connection-named
--      failure can only be stale: it is deleted, and the Book's own
--      preparation then reports its real state. Both run first because
--      deleting a connection would cascade to, and so silently delete, every
--      failure row that names it.
--   2. Deletes the Catalog entry covers no Book selects. A cover a Book selects
--      stays: book_covers references catalog_entry_covers with no ON DELETE
--      clause, and the Book keeps showing it. catalog_entry_covers has no
--      foreign key to the connection, so nothing else would remove them.
--   3. Deletes every opds_connections row. That removes the credentials (the
--      encrypted password is a column of the same row) and, by the existing
--      ON DELETE CASCADE foreign keys, the Catalog index (catalogue_entries),
--      the sync status (catalogue_sync_status) and the catalog_entry aliases
--      (book_aliases).
--   4. Verifies the result and raises, rolling everything back, if any of it
--      is wrong.
--
-- What it keeps: books, source_content_revisions, library_files, Document
-- digests and document_links, analysis and Study progress, book_covers rows,
-- and every calibre_book and strong_bibliographic alias. A Book that was added
-- from a Calibre-Web entry whose identifier is urn:uuid:<uuid> already has its
-- calibre_book alias (migration 000105), so a push of it still reaches that Book
-- and creates no duplicate. A Book 000105 skipped (ambiguous or conflicting
-- UUID, or an entry identifier that is not urn:uuid:<uuid>) loses its only
-- catalog identity here; a later push of it would create a new Book.
--
-- Credential loss: connection credentials cannot be recovered. A learner who
-- ever needs a catalog again would enter it afresh; nothing uses one after this.
--
-- Ownership: the release operator, through the normal startup migration pass.
-- Expected impact: one UPDATE and one DELETE over the few
-- book_preparation_failures rows that name a connection, one DELETE over the unselected catalog_entry_covers rows,
-- and a cascading DELETE over opds_connections, catalogue_entries,
-- catalogue_sync_status and catalog_entry aliases. Row locks only.
--
-- Idempotent and safe to retry. A rerun finds no connection-named failure, no
-- unselected cover and no connection, so it changes nothing. It is one DO block
-- in one transaction, so a failed run leaves no partial change. golang-migrate
-- marks the version dirty when a migration fails and refuses to start until it
-- is cleared: fix the cause, force the version back to the one before 000111
-- (the highest migration below it, 000110; migrate force 110), and restart so
-- this migration runs again.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration restores nothing; deleted connections, credentials, the
-- Catalog index and converted or deleted failures cannot be recovered except from a backup
-- taken before the release.
DO $$
DECLARE
    converted_failures bigint;
    deleted_failures bigint;
    deleted_covers bigint;
    deleted_connections bigint;
    deleted_entries bigint;
    deleted_statuses bigint;
    deleted_aliases bigint;
    selected_before bigint;
    calibre_before bigint;
    remaining bigint;
BEGIN
    SELECT count(*) INTO selected_before FROM public.book_covers;
    SELECT count(*) INTO calibre_before FROM public.book_aliases WHERE alias_type = 'calibre_book';
    SELECT count(*) INTO deleted_entries FROM public.catalogue_entries;
    SELECT count(*) INTO deleted_statuses FROM public.catalogue_sync_status;
    SELECT count(*) INTO deleted_aliases FROM public.book_aliases WHERE alias_type = 'catalog_entry';
    SELECT count(*) INTO deleted_connections FROM public.opds_connections;

    DELETE FROM public.book_preparation_failures f
     WHERE f.connection_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM public.book_push_provenance p
                    WHERE p.owner_id = f.owner_id AND p.book_id = f.book_id);
    GET DIAGNOSTICS deleted_failures = ROW_COUNT;

    UPDATE public.book_preparation_failures
       SET stage = 'entry',
           code = 'catalog_entry_missing',
           connection_id = NULL,
           entry_identifier = NULL
     WHERE connection_id IS NOT NULL;
    GET DIAGNOSTICS converted_failures = ROW_COUNT;

    DELETE FROM public.catalog_entry_covers c
     WHERE NOT EXISTS (SELECT 1 FROM public.book_covers bc
                        WHERE bc.owner_id = c.owner_id
                          AND bc.selected_connection_id = c.connection_id
                          AND bc.selected_source_identifier = c.entry_identifier);
    GET DIAGNOSTICS deleted_covers = ROW_COUNT;

    DELETE FROM public.opds_connections;

    SELECT count(*) INTO remaining FROM public.opds_connections;
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 111: % connections remain', remaining;
    END IF;
    SELECT count(*) INTO remaining FROM public.catalogue_entries;
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 111: % Catalog index entries remain', remaining;
    END IF;
    SELECT count(*) INTO remaining FROM public.catalogue_sync_status;
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 111: % sync statuses remain', remaining;
    END IF;
    SELECT count(*) INTO remaining FROM public.book_aliases WHERE alias_type = 'catalog_entry';
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 111: % catalog-entry aliases remain', remaining;
    END IF;
    SELECT count(*) INTO remaining FROM public.book_preparation_failures WHERE connection_id IS NOT NULL;
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 111: % preparation failures still name a connection', remaining;
    END IF;
    SELECT count(*) INTO remaining FROM public.book_covers;
    IF remaining <> selected_before THEN
        RAISE EXCEPTION 'migration 111: book_covers changed from % to % rows', selected_before, remaining;
    END IF;
    SELECT count(*) INTO remaining FROM public.book_covers bc
     WHERE NOT EXISTS (SELECT 1 FROM public.catalog_entry_covers c
                        WHERE c.owner_id = bc.owner_id
                          AND c.connection_id = bc.selected_connection_id
                          AND c.entry_identifier = bc.selected_source_identifier);
    IF remaining <> 0 THEN
        RAISE EXCEPTION 'migration 111: % selected covers lost their image', remaining;
    END IF;
    SELECT count(*) INTO remaining FROM public.book_aliases WHERE alias_type = 'calibre_book';
    IF remaining <> calibre_before THEN
        RAISE EXCEPTION 'migration 111: calibre_book aliases changed from % to %', calibre_before, remaining;
    END IF;

    RAISE NOTICE 'migration 111: % connections, % Catalog index entries, % sync statuses and % catalog-entry aliases deleted; % preparation failures converted to the push-from-Calibre failure; % stale failures of pushed Books deleted; % unselected entry covers deleted',
        deleted_connections, deleted_entries, deleted_statuses, deleted_aliases, converted_failures, deleted_failures, deleted_covers;
END
$$;

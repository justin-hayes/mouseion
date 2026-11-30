-- Calibre-Web catalog identities to Calibre book identities (ADR 0147
-- decision 2, spec #3010, ticket #3013). DATA ONLY: no table, column,
-- constraint or index changes (ADR 0038); the alias type and its indexes
-- shipped in 000092.
--
-- What it does. A Book added from a Calibre-Web catalog entry carries a
-- catalog-entry alias whose identifier is urn:uuid:<Calibre book uuid>. A push
-- recognises such a Book by that UUID, matched case-insensitively. Deleting an
-- OPDS connection (#3011) cascades its catalog-entry aliases away, so each such
-- Book first gains the Calibre book alias a push would have recorded: alias_type
-- 'calibre_book', namespace 'calibre_uuid', no connection, value the lowercased
-- UUID. A later push then reaches the same Book and creates no duplicate.
--
-- What it does not do. The Book is not marked pushed: no book_push_provenance
-- row is written, and neither books, book_covers nor any metadata column is
-- touched, so title, author and cover keep following catalog sync until the
-- Book's first real push. The catalog-entry aliases are left as they are; #3011
-- deletes them with their connections.
--
-- Which aliases convert. A catalog-entry alias in the source_identifier
-- namespace whose value is 'urn:uuid:' (any case) followed by a UUID in the
-- 8-4-4-4-12 hexadecimal shape the push accepts. A Book with two different such
-- UUIDs gains both aliases. Several catalog aliases of one Book for the same
-- UUID (several connections) give one Calibre alias.
--
-- Skipped and reported (RAISE NOTICE, one line per alias with owner, Book,
-- alias type, namespace and value):
--   * a UUID that names more than one Book of the owner, as a push refuses it
--     (ambiguous_book);
--   * a UUID whose Calibre book alias already belongs to a different Book;
--   * every other catalog-entry alias: not urn:uuid:<uuid>, or not in the
--     source_identifier namespace, since no push could ever match it.
-- A Book that already has the Calibre book alias for its UUID is left as it is
-- and not reported; every other Book naming that UUID is reported as "belongs
-- to another Book", before the ambiguity count applies, as a push would decide. A rerun inserts nothing; it reports the
-- skipped aliases again.
--
-- Ownership: Justin (the operator) runs it with the release and watches the
-- server's migration log; it applies at startup, in the release's one
-- migration pass. Every join is on owner_id, so rows never cross owners.
-- Expected impact: one INSERT per converted UUID and a short write lock on
-- book_aliases. Check afterwards: the converted count in the NOTICE equals the
-- new calibre_book aliases that have no push provenance.
--
-- Verification (ADR 0038). The population is frozen once in a temporary table,
-- so the check reconciles against exactly what was selected. The migration
-- fails, and rolls back, if the rows inserted differ from the population or any
-- member of it ends without its alias.
--
-- Idempotent and safe to retry. Idempotent: a UUID whose Book already has the
-- alias is not selected, so a second run inserts nothing and changes nothing.
-- Retry-safe: it is one DO block in one transaction, so a failed run leaves no
-- partial rows. golang-migrate, however, marks the version dirty when a
-- migration fails and refuses to start until it is cleared: fix the cause,
-- force the version back to 104 (migrate force 104), and restart so this
-- migration runs again.
--
-- Recovery from a bad run: delete every Calibre book alias that has no push
-- provenance, then re-run if wanted. A push writes provenance in the same
-- transaction as its alias, so today the only such aliases are this
-- migration's (and any Calibre book alias a Book held without being pushed,
-- which no code path creates):
--   DELETE FROM public.book_aliases a
--    WHERE a.alias_type = 'calibre_book'
--      AND NOT EXISTS (SELECT 1 FROM public.book_push_provenance p
--                       WHERE p.owner_id = a.owner_id AND p.book_id = a.book_id);
-- The down migration is exactly that: it deletes every calibre_book alias
-- without push provenance, including one that was not made by this migration
-- should such a row ever exist. It restores the
-- previous state only until a Book is pushed, or until #3011's migration has
-- deleted the catalog-entry aliases (the alias would then be the Book's only
-- identity): forward-only in production (ADR 0038, ADR 0070).
DO $convert$
DECLARE
    expected bigint;
    written bigint;
    covered bigint;
    skipped record;
    skipped_total bigint := 0;
BEGIN
    DROP TABLE IF EXISTS pg_temp.calibre_alias_catalogue;
    DROP TABLE IF EXISTS pg_temp.calibre_alias_facts;
    DROP TABLE IF EXISTS pg_temp.calibre_alias_targets;
    DROP TABLE IF EXISTS pg_temp.calibre_alias_skipped;

    -- Every catalog-entry alias, with its UUID when it has the convertible form.
    CREATE TEMPORARY TABLE calibre_alias_catalogue ON COMMIT DROP AS
    SELECT a.owner_id, a.book_id, a.alias_type, a.namespace, a.value,
           CASE WHEN a.namespace = 'source_identifier'
                 AND a.value ~* '^urn:uuid:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
                THEN lower(substr(a.value, 10))
           END AS uuid
      FROM public.book_aliases a
     WHERE a.alias_type = 'catalog_entry';

    -- Per owner and UUID, once: how many Books name it and which Books already
    -- hold its Calibre book alias.
    CREATE TEMPORARY TABLE calibre_alias_facts ON COMMIT DROP AS
    SELECT n.owner_id, n.uuid, n.namers,
           COALESCE((SELECT array_agg(DISTINCT x.book_id) FROM public.book_aliases x
                      WHERE x.owner_id = n.owner_id AND x.value = n.uuid
                        AND (x.alias_type = 'calibre_book' OR (x.namespace = 'calibre_uuid' AND x.connection_id IS NULL))),
                    '{}') AS holders
      FROM (SELECT owner_id, uuid, count(DISTINCT book_id) AS namers
              FROM calibre_alias_catalogue
             WHERE uuid IS NOT NULL
             GROUP BY owner_id, uuid) n;

    -- Each skipped alias with its reason, as a push would decide it: a Book
    -- that holds the alias is left as it is and not reported; another Book
    -- naming a held UUID is reported as belonging elsewhere, before the
    -- ambiguity count applies.
    CREATE TEMPORARY TABLE calibre_alias_skipped ON COMMIT DROP AS
    SELECT r.owner_id, r.book_id, r.alias_type, r.namespace, r.value, r.reason
      FROM (SELECT c.owner_id, c.book_id, c.alias_type, c.namespace, c.value,
                   CASE
                       WHEN c.uuid IS NULL THEN 'not urn:uuid:<uuid>'
                       WHEN c.book_id = ANY (f.holders) THEN NULL
                       WHEN cardinality(f.holders) > 0 THEN 'Calibre book alias belongs to another Book'
                       WHEN f.namers > 1 THEN 'UUID names more than one Book'
                   END AS reason
              FROM calibre_alias_catalogue c
              LEFT JOIN calibre_alias_facts f ON f.owner_id = c.owner_id AND f.uuid = c.uuid) r
     WHERE r.reason IS NOT NULL;

    -- The population: one row per Book and UUID that is not skipped and does
    -- not have the alias yet.
    CREATE TEMPORARY TABLE calibre_alias_targets ON COMMIT DROP AS
    SELECT DISTINCT c.owner_id, c.book_id, c.uuid
      FROM calibre_alias_catalogue c
     WHERE c.uuid IS NOT NULL
       AND NOT EXISTS (SELECT 1 FROM calibre_alias_skipped s
                        WHERE s.owner_id = c.owner_id AND s.book_id = c.book_id AND s.value = c.value)
       AND NOT EXISTS (SELECT 1 FROM public.book_aliases x
                        WHERE x.owner_id = c.owner_id AND x.book_id = c.book_id AND x.value = c.uuid
                          AND (x.alias_type = 'calibre_book' OR (x.namespace = 'calibre_uuid' AND x.connection_id IS NULL)));

    SELECT count(*) INTO expected FROM calibre_alias_targets;

    INSERT INTO public.book_aliases (owner_id, book_id, alias_type, namespace, value, connection_id)
    SELECT t.owner_id, t.book_id, 'calibre_book', 'calibre_uuid', t.uuid, NULL
      FROM calibre_alias_targets t;
    GET DIAGNOSTICS written = ROW_COUNT;

    SELECT count(*) INTO covered
      FROM calibre_alias_targets t
      JOIN public.book_aliases a ON a.owner_id = t.owner_id AND a.book_id = t.book_id
       AND a.alias_type = 'calibre_book' AND a.namespace = 'calibre_uuid' AND a.value = t.uuid
       AND a.connection_id IS NULL;

    IF written <> expected OR covered <> expected THEN
        RAISE EXCEPTION 'Calibre book alias conversion verification failed: % aliases selected, % inserted, % present afterwards',
            expected, written, covered;
    END IF;

    FOR skipped IN SELECT * FROM calibre_alias_skipped ORDER BY owner_id, book_id, value LOOP
        skipped_total := skipped_total + 1;
        RAISE NOTICE 'Calibre book alias conversion skipped (%): owner %, book %, alias % % %',
            skipped.reason, skipped.owner_id, skipped.book_id, skipped.alias_type, skipped.namespace, skipped.value;
    END LOOP;
    RAISE NOTICE 'Calibre book alias conversion: % catalog UUIDs became Calibre book aliases; % catalog-entry aliases were skipped',
        written, skipped_total;
END
$convert$;

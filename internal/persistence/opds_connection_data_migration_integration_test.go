//go:build integration

package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/require"
)

const (
	opdsDataMigration     = 111
	opdsDataMigrationFile = "000111_delete_opds_connection_data.up.sql"
)

// TestDeleteOPDSConnectionDataMigration seeds connection data around Books of
// every kind, runs migration 111 and proves what it deletes, what it converts,
// what it keeps, that a push still reaches the converted Book, and that a rerun
// changes nothing.
func TestDeleteOPDSConnectionDataMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresBefore(t, ctx, opdsDataMigration)
	store := openIntegrationStore(t, ctx, databaseURL)
	defaultRetiredBookLanguageState(t, ctx, pool)
	addMatchedConventionSnapshotColumns(t, ctx, pool)
	addLibraryFileMainTextConfirmationColumn(t, ctx, pool)
	owner, err := store.CreateUser(ctx, "opds-data-owner")
	require.NoError(t, err)
	other, err := store.CreateUser(ctx, "opds-data-other")
	require.NoError(t, err)
	connection := addFailureConnection(t, ctx, store, owner.ID, "Calibre-Web")
	otherConnection := addFailureConnection(t, ctx, store, other.ID, "Other Calibre-Web")
	library, err := store.CreateCalibreLibrary(ctx, owner.ID, "Shelf", "opds-data-shelf", "key-hash")
	require.NoError(t, err)

	const (
		convertedUUID = "11111111-2222-3333-4444-555555555555"
		pushedUUID    = "99999999-8888-7777-6666-555555555555"
	)
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	newBook := func(ownerID, title string) string {
		book, err := store.CreateBook(ctx, domain.Book{OwnerID: ownerID, Title: title, Author: "Catalog author", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
		require.NoError(t, err)
		return book.ID
	}
	alias := func(ownerID, connectionID, book, identifier string) {
		exec(`INSERT INTO book_aliases(owner_id, book_id, alias_type, namespace, value, connection_id) VALUES ($1,$2,'catalog_entry','source_identifier',$3,$4)`, ownerID, book, identifier, connectionID)
	}
	cover := func(ownerID, connectionID, entry string) {
		exec(`INSERT INTO catalog_entry_covers(owner_id, connection_id, entry_identifier, state, advertised_at, media_type, content_hash, width, height, bytes)
			VALUES ($1,$2,$3,'available',now(),'image/gif','hash',1,1,'cover')`, ownerID, connectionID, entry)
	}
	failure := func(ownerID, book, connectionID, entry, stage, code string) {
		exec(`INSERT INTO book_preparation_failures(owner_id, book_id, connection_id, entry_identifier, stage, code, failed_at) VALUES ($1,$2,NULLIF($3,'')::uuid,NULLIF($4,''),$5,$6,'2025-01-02T03:04:05Z')`, ownerID, book, connectionID, entry, stage, code)
	}

	// A Book added from a Calibre-Web entry: catalog alias, the Calibre alias
	// migration 105 wrote, a selected cover and a fetch failure.
	converted := newBook(owner.ID, "Converted")
	alias(owner.ID, connection.ID, converted, "urn:uuid:"+convertedUUID)
	exec(`INSERT INTO book_aliases(owner_id, book_id, alias_type, namespace, value) VALUES ($1,$2,'calibre_book','calibre_uuid',$3)`, owner.ID, converted, convertedUUID)
	cover(owner.ID, connection.ID, "urn:uuid:"+convertedUUID)
	exec(`INSERT INTO book_covers(owner_id, book_id, selected_connection_id, selected_source_identifier) VALUES ($1,$2,$3,$4)`, owner.ID, converted, connection.ID, "urn:uuid:"+convertedUUID)
	failure(owner.ID, converted, connection.ID, "urn:uuid:"+convertedUUID, "fetch", "download_failed")
	exec(`INSERT INTO document_links(owner_id, document_digest, book_id, how) VALUES ($1,'abc123',$2,'automatic')`, owner.ID, converted)
	// Its content revision accepts a Catalog file's Document digest (ADR 0149).
	extraction, err := epub.ExtractV2(testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt")))
	require.NoError(t, err)
	content := zipMagicPadded(len("converted"), 4000)
	sum := sha256.Sum256(content)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	var sourceID, revisionID string
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO source_materials(owner_id, language, source_identifier, title, media_type, content_hash, content, full_text)
		VALUES ($1, 'de', 'converted', 'Converted', 'application/epub+zip', $2, $3, $4) RETURNING id::text`,
		owner.ID, digest, content, extraction.Book.FullText).Scan(&sourceID))
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content, full_text, document_digest)
		VALUES ($1, $2, 1, $3, $4, $5, $6) RETURNING revision_id::text`,
		owner.ID, sourceID, digest, content, extraction.Book.FullText, strings.Repeat("c", 32)).Scan(&revisionID))
	_, err = pool.Exec(ctx, `UPDATE source_materials SET book_id = $3, current_content_revision_id = $4 WHERE owner_id = $1 AND id = $2`, owner.ID, sourceID, converted, revisionID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO source_content_revision_document_digests(owner_id, revision_id, document_digest, origin) VALUES ($1, $2, $3, 'catalog_file')`,
		owner.ID, revisionID, strings.Repeat("c", 32))
	require.NoError(t, err)
	// Another Book with an import failure and an unselected cover.
	importing := newBook(owner.ID, "Importing")
	alias(owner.ID, connection.ID, importing, "entry-import")
	cover(owner.ID, connection.ID, "entry-import")
	failure(owner.ID, importing, connection.ID, "entry-import", "import", "import_failed")
	// A Book whose entry-stage failure already names no connection.
	bare := newBook(owner.ID, "Bare entry failure")
	failure(owner.ID, bare, "", "", "entry", "catalog_entry_missing")
	// A Classical Book keeps its reading-unit failure.
	require.NoError(t, store.ReconcileClassicalManifest(ctx, classicalAddDefinitions()))
	report, err := store.AddClassicalReadingUnits(ctx, owner.ID, []string{"work-1"})
	require.NoError(t, err)
	classicalBook := report.Books[0].BookID
	var unitKey string
	var revision int
	require.NoError(t, pool.QueryRow(ctx, `SELECT ru.definition_key, ru.revision FROM book_reading_units bru JOIN reading_units ru ON ru.id = bru.reading_unit_id WHERE bru.owner_id = $1 AND bru.book_id = $2`, owner.ID, classicalBook).Scan(&unitKey, &revision))
	exec(`INSERT INTO book_preparation_failures(owner_id, book_id, reading_unit_key, definition_revision, stage, code) VALUES ($1,$2,$3,$4,'fetch','download_failed')`, owner.ID, classicalBook, unitKey, revision)
	// A pushed Book that also carries a catalog alias and a connection failure.
	pushed, err := store.PushCalibreBook(ctx, domain.CalibrePushBook{
		OwnerID: owner.ID, CalibreLibraryID: library.ID, CalibreUUID: pushedUUID, Title: "Pushed", Author: "Goethe", Language: "de",
		File: domain.LibraryFile{SHA256: strings.Repeat("ab", 32), DocumentDigest: strings.Repeat("d", 32), Size: 10},
	})
	require.NoError(t, err)
	alias(owner.ID, connection.ID, pushed.BookID, "urn:uuid:"+pushedUUID)
	failure(owner.ID, pushed.BookID, connection.ID, "urn:uuid:"+pushedUUID, "source", "unsupported")
	// Another owner's connection data goes too.
	theirs := newBook(other.ID, "Theirs")
	alias(other.ID, otherConnection.ID, theirs, "their-entry")
	cover(other.ID, otherConnection.ID, "their-entry")
	failure(other.ID, theirs, otherConnection.ID, "their-entry", "fetch", "download_failed")
	exec(`INSERT INTO catalogue_sync_status(owner_id, connection_id, state) VALUES ($1,$2,'synced')`, owner.ID, connection.ID)
	exec(`INSERT INTO catalogue_entries(connection_id, entry_identifier, title, author, language_tag, epub_href, last_seen_sync) VALUES ($1,'indexed','Indexed','A','de','https://c.example/a.epub',now())`, connection.ID)

	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		require.NoError(t, pool.QueryRow(ctx, query, args...).Scan(&n))
		return n
	}
	// A fingerprint of every table the migration must not touch.
	fingerprint := func() string {
		t.Helper()
		var out []string
		for _, query := range []string{
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.id), '')) FROM books t`,
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.id), '')) FROM library_files t`,
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.revision_id), '')) FROM source_content_revisions t`,
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.owner_id, t.revision_id, t.document_digest), '')) FROM source_content_revision_document_digests t`,
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.owner_id, t.document_digest), '')) FROM document_links t`,
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.id), '')) FROM study_progress t`,
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.owner_id, t.book_id), '')) FROM book_covers t`,
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.owner_id, t.book_id, t.value), '')) FROM book_aliases t WHERE alias_type <> 'catalog_entry'`,
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.owner_id, t.book_id), '')) FROM book_push_provenance t`,
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.owner_id, t.book_id), '')) FROM book_preparation_failures t WHERE reading_unit_key IS NOT NULL`,
		} {
			var s string
			require.NoError(t, pool.QueryRow(ctx, query).Scan(&s))
			out = append(out, s)
		}
		return strings.Join(out, "|")
	}
	coverState := func(book string) string {
		t.Helper()
		var s string
		require.NoError(t, pool.QueryRow(ctx, `SELECT state || '/' || width || 'x' || height FROM book_cover_states WHERE book_id = $1`, book).Scan(&s))
		return s
	}
	require.NotZero(t, count(`SELECT count(*) FROM library_files`))
	require.NotZero(t, count(`SELECT count(*) FROM book_push_provenance`))
	require.NotZero(t, count(`SELECT count(*) FROM source_content_revision_document_digests`))
	booksBefore, untouchedBefore, coverBefore := count(`SELECT count(*) FROM books`), fingerprint(), coverState(converted)
	require.Equal(t, "available/1x1", coverBefore)

	moveApplicationMigrationsTo(t, databaseURL, opdsDataMigration)

	failureOf := func(book string) string {
		t.Helper()
		var s string
		require.NoError(t, pool.QueryRow(ctx, `SELECT stage || '/' || code || '/' || coalesce(connection_id::text, '') || '/' || coalesce(entry_identifier, '') || '/' || to_char(failed_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS') FROM book_preparation_failures WHERE book_id = $1`, book).Scan(&s))
		return s
	}
	t.Run("no connection, credential, index entry, sync status or catalog-entry alias remains", func(t *testing.T) {
		require.Zero(t, count(`SELECT count(*) FROM opds_connections`))
		require.Zero(t, count(`SELECT count(*) FROM catalogue_entries`))
		require.Zero(t, count(`SELECT count(*) FROM catalogue_sync_status`))
		require.Zero(t, count(`SELECT count(*) FROM book_aliases WHERE alias_type = 'catalog_entry'`))
	})
	t.Run("every connection-named failure of an unpushed Book becomes the entry-stage push-from-Calibre failure", func(t *testing.T) {
		const entryFailure = "entry/catalog_entry_missing///2025-01-02T03:04:05"
		for name, book := range map[string]string{"fetch": converted, "import": importing, "other owner": theirs, "already entry": bare} {
			require.Equal(t, entryFailure, failureOf(book), name)
		}
		require.Zero(t, count(`SELECT count(*) FROM book_preparation_failures WHERE connection_id IS NOT NULL OR entry_identifier IS NOT NULL`))
	})
	t.Run("a pushed Book's stale connection failure is deleted, not turned into push guidance", func(t *testing.T) {
		require.Zero(t, count(`SELECT count(*) FROM book_preparation_failures WHERE book_id = $1`, pushed.BookID))
	})
	t.Run("a Classical reading-unit failure is untouched", func(t *testing.T) {
		require.Equal(t, 1, count(`SELECT count(*) FROM book_preparation_failures WHERE book_id = $1 AND reading_unit_key = $2 AND stage = 'fetch'`, classicalBook, unitKey))
	})
	t.Run("a selected cover survives and shows; an unselected one is gone", func(t *testing.T) {
		require.Equal(t, 1, count(`SELECT count(*) FROM catalog_entry_covers`))
		require.Equal(t, 1, count(`SELECT count(*) FROM catalog_entry_covers WHERE entry_identifier = $1`, "urn:uuid:"+convertedUUID))
		require.Equal(t, coverBefore, coverState(converted))
	})
	t.Run("Books, revisions, digests, links, Study progress and Calibre aliases are unchanged", func(t *testing.T) {
		require.Equal(t, booksBefore, count(`SELECT count(*) FROM books`))
		require.Equal(t, untouchedBefore, fingerprint())
	})
	t.Run("a push of a converted Book reaches it and creates no duplicate", func(t *testing.T) {
		result, err := store.PushCalibreBook(ctx, domain.CalibrePushBook{
			OwnerID: owner.ID, CalibreLibraryID: library.ID, CalibreUUID: convertedUUID, Title: "Pushed title", Author: "Goethe", Language: "de",
			File: domain.LibraryFile{SHA256: strings.Repeat("cd", 32), DocumentDigest: strings.Repeat("e", 32), Size: 10},
		})
		require.NoError(t, err)
		require.Equal(t, converted, result.BookID)
		require.Equal(t, booksBefore, count(`SELECT count(*) FROM books`))
		require.Equal(t, 1, count(`SELECT count(*) FROM book_aliases WHERE alias_type = 'calibre_book' AND value = $1`, convertedUUID))
	})

	// A rerun changes nothing: capture the whole state, rerun with notices.
	snapshot := func() string {
		t.Helper()
		var s string
		require.NoError(t, pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM opds_connections)::text || '|' || (SELECT md5(coalesce(string_agg(t::text, '' ORDER BY owner_id, book_id), '')) FROM book_preparation_failures t) || '|' || (SELECT md5(coalesce(string_agg(t::text, '' ORDER BY owner_id, connection_id, entry_identifier), '')) FROM catalog_entry_covers t) || '|' || (SELECT md5(coalesce(string_agg(t::text, '' ORDER BY owner_id, book_id, alias_type, value), '')) FROM book_aliases t)`).Scan(&s))
		return s
	}
	before := snapshot()
	script, err := migrations.FS.ReadFile(opdsDataMigrationFile)
	require.NoError(t, err)
	config, err := pgx.ParseConfig(databaseURL)
	require.NoError(t, err)
	var notices []string
	config.OnNotice = func(_ *pgconn.PgConn, notice *pgconn.Notice) { notices = append(notices, notice.Message) }
	conn, err := pgx.ConnectConfig(ctx, config)
	require.NoError(t, err)
	defer func() { require.NoError(t, conn.Close(ctx)) }()
	_, err = conn.Exec(ctx, string(script))
	require.NoError(t, err)
	t.Run("a rerun changes nothing", func(t *testing.T) {
		require.Equal(t, before, snapshot())
		require.Contains(t, strings.Join(notices, "\n"), "0 connections, 0 Catalog index entries, 0 sync statuses and 0 catalog-entry aliases deleted; 0 preparation failures converted")
	})
}

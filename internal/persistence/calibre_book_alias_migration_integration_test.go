//go:build integration

package persistence

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/require"
)

const (
	calibreAliasMigration     = 105
	calibreAliasMigrationFile = "000105_calibre_book_aliases_from_catalogue_uuids.up.sql"
	calibreAliasDownFile      = "000105_calibre_book_aliases_from_catalogue_uuids.down.sql"
)

// TestCalibreBookAliasMigrationConvertsCatalogueUUIDs seeds every case the
// conversion decides, runs migration 105 and proves what it converts, what it
// skips and reports, that a rerun changes nothing, that catalog sync still owns
// the converted Book, and that the recovery statement restores the old state.
func TestCalibreBookAliasMigrationConvertsCatalogueUUIDs(t *testing.T) {
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error { return migrateApplicationTo(url, calibreAliasMigration-1) })
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "calibre-alias-owner", false)
	require.NoError(t, err)
	other, err := store.CreateUser(ctx, "calibre-alias-other", false)
	require.NoError(t, err)
	connection := addFailureConnection(t, ctx, store, owner.ID, "Calibre-Web")
	secondConnection := addFailureConnection(t, ctx, store, owner.ID, "Calibre-Web copy")
	thirdConnection := addFailureConnection(t, ctx, store, owner.ID, "Calibre-Web third")
	otherConnection := addFailureConnection(t, ctx, store, other.ID, "Other Calibre-Web")

	const (
		single      = "11111111-2222-3333-4444-555555555555"
		twoBooks    = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
		taken       = "99999999-8888-7777-6666-555555555555"
		have        = "12121212-3434-5656-7878-909090909090"
		second      = "abababab-0000-1111-2222-333333333333"
		crossOwners = "fedcba98-7654-3210-fedc-ba9876543210"
		held        = "01010101-0202-0303-0404-050505050505"
	)
	newBook := func(ownerID, title string) string {
		book, err := store.CreateBook(ctx, domain.Book{OwnerID: ownerID, Title: title, Author: "Catalog author", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
		require.NoError(t, err)
		return book.ID
	}
	catalogueAlias := func(ownerID, connectionID, book, identifier string) {
		_, err := pool.Exec(ctx, `INSERT INTO book_aliases(owner_id, book_id, alias_type, namespace, value, connection_id) VALUES ($1,$2,'catalog_entry','source_identifier',$3,$4)`, ownerID, book, identifier, connectionID)
		require.NoError(t, err)
	}
	calibreAlias := func(ownerID, book, uuid string) {
		_, err := pool.Exec(ctx, `INSERT INTO book_aliases(owner_id, book_id, alias_type, namespace, value) VALUES ($1,$2,'calibre_book','calibre_uuid',$3)`, ownerID, book, uuid)
		require.NoError(t, err)
	}

	converted := newBook(owner.ID, "Converted")
	catalogueAlias(owner.ID, connection.ID, converted, "URN:UUID:"+"11111111-2222-3333-4444-55555555555A")
	catalogueAlias(owner.ID, secondConnection.ID, converted, "urn:uuid:"+single[:35]+"a")
	twice := newBook(owner.ID, "Two UUIDs")
	catalogueAlias(owner.ID, connection.ID, twice, "urn:uuid:"+second)
	catalogueAlias(owner.ID, connection.ID, twice, "urn:uuid:"+have)
	calibreAlias(owner.ID, twice, have)
	ambiguousOne, ambiguousTwo := newBook(owner.ID, "Ambiguous one"), newBook(owner.ID, "Ambiguous two")
	catalogueAlias(owner.ID, connection.ID, ambiguousOne, "urn:uuid:"+twoBooks)
	catalogueAlias(owner.ID, secondConnection.ID, ambiguousTwo, "urn:uuid:"+twoBooks)
	conflicting, holder := newBook(owner.ID, "Conflicting"), newBook(owner.ID, "Holder")
	catalogueAlias(owner.ID, connection.ID, conflicting, "urn:uuid:"+taken)
	calibreAlias(owner.ID, holder, taken)
	heldHolder, heldOne, heldTwo := newBook(owner.ID, "Held holder"), newBook(owner.ID, "Held one"), newBook(owner.ID, "Held two")
	catalogueAlias(owner.ID, connection.ID, heldHolder, "urn:uuid:"+held)
	catalogueAlias(owner.ID, thirdConnection.ID, heldOne, "urn:uuid:"+held)
	catalogueAlias(owner.ID, secondConnection.ID, heldTwo, "urn:uuid:"+held)
	calibreAlias(owner.ID, heldHolder, held)
	notUUID, notURN := newBook(owner.ID, "Not a UUID"), newBook(owner.ID, "Not urn:uuid")
	catalogueAlias(owner.ID, connection.ID, notUUID, "urn:uuid:not-a-uuid")
	catalogueAlias(owner.ID, connection.ID, notURN, "https://catalog.example/entry/1")
	crossOwner, theirs := newBook(owner.ID, "Mine"), newBook(other.ID, "Theirs")
	catalogueAlias(owner.ID, connection.ID, crossOwner, "urn:uuid:"+crossOwners)
	catalogueAlias(other.ID, otherConnection.ID, theirs, "urn:uuid:"+crossOwners)

	titles := func() map[string]string {
		rows, err := pool.Query(ctx, `SELECT id::text, title || '/' || author FROM books`)
		require.NoError(t, err)
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var id, title string
			require.NoError(t, rows.Scan(&id, &title))
			out[id] = title
		}
		require.NoError(t, rows.Err())
		return out
	}
	aliases := func(predicate string) []string {
		rows, err := pool.Query(ctx, `SELECT book_id::text || '|' || alias_type || '|' || namespace || '|' || value FROM book_aliases WHERE `+predicate+` ORDER BY 1`)
		require.NoError(t, err)
		defer rows.Close()
		var out []string
		for rows.Next() {
			var row string
			require.NoError(t, rows.Scan(&row))
			out = append(out, row)
		}
		require.NoError(t, rows.Err())
		return out
	}
	catalogueBefore, titlesBefore := aliases(`alias_type = 'catalog_entry'`), titles()

	moveApplicationMigrationsTo(t, databaseURL, calibreAliasMigration)

	calibre := func(book string) []string { return aliases(`alias_type = 'calibre_book' AND book_id = '` + book + `'`) }
	t.Run("a mixed-case UUID becomes one lowercase alias however many catalog aliases name it", func(t *testing.T) {
		require.Equal(t, []string{converted + "|calibre_book|calibre_uuid|11111111-2222-3333-4444-55555555555a"}, calibre(converted))
	})
	t.Run("a Book with two UUIDs gains both and keeps the one it had", func(t *testing.T) {
		require.Equal(t, []string{
			twice + "|calibre_book|calibre_uuid|" + have,
			twice + "|calibre_book|calibre_uuid|" + second,
		}, calibre(twice))
	})
	t.Run("ambiguous, conflicting and unconvertible aliases gain nothing", func(t *testing.T) {
		for name, book := range map[string]string{"ambiguous one": ambiguousOne, "ambiguous two": ambiguousTwo, "conflicting": conflicting, "held one": heldOne, "held two": heldTwo, "not a UUID": notUUID, "not urn:uuid": notURN} {
			require.Empty(t, calibre(book), name)
		}
	})
	t.Run("existing aliases are unchanged", func(t *testing.T) {
		require.Equal(t, []string{holder + "|calibre_book|calibre_uuid|" + taken}, calibre(holder))
		require.Equal(t, []string{heldHolder + "|calibre_book|calibre_uuid|" + held}, calibre(heldHolder))
	})
	t.Run("each owner's Book converts for itself", func(t *testing.T) {
		require.Len(t, calibre(crossOwner), 1)
		require.Len(t, calibre(theirs), 1)
	})
	t.Run("no Book is marked pushed", func(t *testing.T) {
		var provenance int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM book_push_provenance`).Scan(&provenance))
		require.Zero(t, provenance)
	})
	t.Run("catalog-entry aliases, title and author are untouched", func(t *testing.T) {
		require.Equal(t, catalogueBefore, aliases(`alias_type = 'catalog_entry'`))
		require.Equal(t, titlesBefore, titles())
	})

	// A rerun inserts nothing, and still reports the skipped aliases.
	snapshot := aliases(`TRUE`)
	script, err := migrations.FS.ReadFile(calibreAliasMigrationFile)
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
	joined := strings.Join(notices, "\n")
	reported := func(book, reason string) bool {
		return strings.Contains(joined, "skipped ("+reason+"): owner "+owner.ID+", book "+book+",")
	}
	t.Run("a rerun inserts nothing", func(t *testing.T) {
		require.Equal(t, snapshot, aliases(`TRUE`))
		require.Contains(t, joined, "0 catalog UUIDs became Calibre book aliases")
	})
	t.Run("a UUID naming two Books is reported as ambiguous", func(t *testing.T) {
		require.True(t, reported(ambiguousOne, "UUID names more than one Book"), joined)
		require.True(t, reported(ambiguousTwo, "UUID names more than one Book"), joined)
	})
	t.Run("a UUID whose alias belongs to another Book is reported", func(t *testing.T) {
		require.True(t, reported(conflicting, "Calibre book alias belongs to another Book"), joined)
	})
	t.Run("a holder is not reported and the Books naming its UUID belong elsewhere", func(t *testing.T) {
		require.True(t, reported(heldOne, "Calibre book alias belongs to another Book"), joined)
		require.True(t, reported(heldTwo, "Calibre book alias belongs to another Book"), joined)
		require.NotContains(t, joined, "book "+heldHolder+",")
		require.NotContains(t, joined, "book "+twice+",")
	})
	t.Run("other catalog-entry aliases are reported", func(t *testing.T) {
		require.True(t, reported(notUUID, "not urn:uuid:<uuid>"), joined)
		require.True(t, reported(notURN, "not urn:uuid:<uuid>"), joined)
		require.Contains(t, joined, "urn:uuid:not-a-uuid")
		require.Contains(t, joined, "https://catalog.example/entry/1")
	})

	t.Run("before any push, catalog sync still owns the converted Book", func(t *testing.T) {
		result, err := store.UpdateCatalogueBookMetadata(ctx, owner.ID, connection.ID, "URN:UUID:11111111-2222-3333-4444-55555555555A", "Synced title", "Synced author")
		require.NoError(t, err)
		require.True(t, result.Updated)
		require.Equal(t, converted, result.Book.ID)
		require.Equal(t, "Synced title", result.Book.Title)
	})

	// Recovery: the down script deletes every calibre_book alias without
	// provenance, including the pre-existing one on twice, and keeps the Book
	// that has provenance.
	library, err := store.CreateCalibreLibrary(ctx, owner.ID, "Study Calibre", "alias-recovery", "key-hash")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO book_push_provenance(owner_id, book_id, calibre_library_id) VALUES ($1,$2,$3)`, owner.ID, holder, library.ID)
	require.NoError(t, err)
	down, err := migrations.FS.ReadFile(calibreAliasDownFile)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(down))
	require.NoError(t, err)
	t.Run("the down script deletes the aliases without provenance only", func(t *testing.T) {
		require.Equal(t, []string{holder + "|calibre_book|calibre_uuid|" + taken}, aliases(`alias_type = 'calibre_book'`))
		require.Equal(t, catalogueBefore, aliases(`alias_type = 'catalog_entry'`))
	})
	_, err = pool.Exec(ctx, string(script))
	require.NoError(t, err)
	t.Run("the conversion can run again after recovery", func(t *testing.T) {
		require.Len(t, calibre(converted), 1)
	})
}

//go:build integration

package persistence

import (
	"context"
	"errors"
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
	coverCopyMigration     = 124
	coverCopyMigrationFile = "000124_copy_selected_catalog_covers.up.sql"
)

// TestCopySelectedCatalogCoversMigration seeds a selected Catalog-entry image
// on every kind of Book, runs migration 124 and proves which covers it copies,
// which Books it skips, and that a rerun changes nothing.
func TestCopySelectedCatalogCoversMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error { return migrateApplicationBefore(url, coverCopyMigration) })
	store := openIntegrationStore(t, ctx, databaseURL)
	defaultRetiredBookLanguageState(t, ctx, pool)
	owner, err := store.CreateUser(ctx, "cover-copy-owner")
	require.NoError(t, err)
	connection := insertTestConnection(t, ctx, pool, owner.ID, "Cover copy")
	library, err := store.CreateCalibreLibrary(ctx, owner.ID, "Shelf", "cover-copy-shelf", "key-hash")
	require.NoError(t, err)

	exec := func(query string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	newBook := func(title string) string {
		book, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: title, Author: "Catalog author", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
		require.NoError(t, err)
		return book.ID
	}
	entryCover := func(entry, state string) {
		if state == "available" {
			exec(`INSERT INTO catalog_entry_covers(owner_id, connection_id, entry_identifier, state, advertised_at, media_type, content_hash, width, height, bytes)
				VALUES ($1,$2,$3,'available',now(),'image/png',$4,4,6,$5)`,
				owner.ID, connection.ID, entry, "hash-"+entry, []byte(entry+" bytes"))
			return
		}
		exec(`INSERT INTO catalog_entry_covers(owner_id, connection_id, entry_identifier, state, advertised_at, failure_reason)
			VALUES ($1,$2,$3,$4,now(),'fetch failed')`, owner.ID, connection.ID, entry, state)
	}
	selectEntry := func(book, entry string) {
		exec(`INSERT INTO book_covers(owner_id, book_id, selected_connection_id, selected_source_identifier)
			VALUES ($1,$2,$3,$4)`, owner.ID, book, connection.ID, entry)
	}
	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		require.NoError(t, pool.QueryRow(ctx, query, args...).Scan(&n))
		return n
	}

	copied := newBook("Available selection")
	entryCover("entry-copied", "available")
	selectEntry(copied, "entry-copied")
	pending := newBook("Pending selection")
	entryCover("entry-pending", "pending")
	selectEntry(pending, "entry-pending")
	unavailable := newBook("Unavailable selection")
	entryCover("entry-unavailable", "unavailable")
	selectEntry(unavailable, "entry-unavailable")
	pushed := newBook("Pushed Book")
	entryCover("entry-pushed", "available")
	selectEntry(pushed, "entry-pushed")
	exec(`INSERT INTO book_push_provenance(owner_id, book_id, calibre_library_id) VALUES ($1,$2,$3)`, owner.ID, pushed, library.ID)
	existing := newBook("Existing Book cover")
	entryCover("entry-existing", "available")
	selectEntry(existing, "entry-existing")
	exec(`INSERT INTO book_pushed_covers(owner_id, book_id, media_type, width, height, content_hash, bytes)
		VALUES ($1,$2,'image/gif',1,1,'existing-hash','existing cover')`, owner.ID, existing)

	selectionsBefore := count(`SELECT count(*) FROM book_covers`)
	moveApplicationMigrationsTo(t, databaseURL, coverCopyMigration)

	type bookCover struct {
		mediaType, contentHash string
		width, height          int
		bytes                  []byte
	}
	coverOf := func(book string) (bookCover, bool) {
		t.Helper()
		var c bookCover
		err := pool.QueryRow(ctx, `SELECT media_type, width, height, content_hash, bytes FROM book_pushed_covers WHERE owner_id = $1 AND book_id = $2`, owner.ID, book).
			Scan(&c.mediaType, &c.width, &c.height, &c.contentHash, &c.bytes)
		if errors.Is(err, pgx.ErrNoRows) {
			return bookCover{}, false
		}
		require.NoError(t, err)
		return c, true
	}

	t.Run("an available selection on a never-pushed Book is copied", func(t *testing.T) {
		cover, ok := coverOf(copied)
		require.True(t, ok)
		require.Equal(t, "image/png", cover.mediaType)
		require.Equal(t, 4, cover.width)
		require.Equal(t, 6, cover.height)
		require.Equal(t, "hash-entry-copied", cover.contentHash)
		require.Equal(t, []byte("entry-copied bytes"), cover.bytes)
	})
	t.Run("a pushed Book is not copied", func(t *testing.T) {
		_, ok := coverOf(pushed)
		require.False(t, ok)
	})
	t.Run("a Book that already has a Book cover keeps it", func(t *testing.T) {
		cover, ok := coverOf(existing)
		require.True(t, ok)
		require.Equal(t, "image/gif", cover.mediaType)
		require.Equal(t, 1, cover.width)
		require.Equal(t, 1, cover.height)
		require.Equal(t, "existing-hash", cover.contentHash)
		require.Equal(t, []byte("existing cover"), cover.bytes)
	})
	for name, book := range map[string]string{"a pending selection is not copied": pending, "an unavailable selection is not copied": unavailable} {
		t.Run(name, func(t *testing.T) {
			_, ok := coverOf(book)
			require.False(t, ok)
		})
	}
	t.Run("selection pointers and Books are unchanged", func(t *testing.T) {
		require.Equal(t, selectionsBefore, count(`SELECT count(*) FROM book_covers`))
		require.Equal(t, 2, count(`SELECT count(*) FROM book_pushed_covers`), "only the copied row was added")
	})

	// A rerun changes nothing: capture the whole cover table, rerun with notices.
	snapshot := func() string {
		t.Helper()
		var s string
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*)::text || '|' || md5(coalesce(string_agg(t::text, '' ORDER BY owner_id, book_id), '')) FROM book_pushed_covers t`).Scan(&s))
		return s
	}
	before := snapshot()
	script, err := migrations.FS.ReadFile(coverCopyMigrationFile)
	require.NoError(t, err)
	config, err := pgx.ParseConfig(databaseURL)
	require.NoError(t, err)
	var notices []string
	config.OnNotice = func(_ *pgconn.PgConn, notice *pgconn.Notice) { notices = append(notices, notice.Message) }
	conn, err := pgx.ConnectConfig(ctx, config)
	require.NoError(t, err)
	testutil.Cleanup(t, "notice connection", func() error { return conn.Close(ctx) })
	_, err = conn.Exec(ctx, string(script))
	require.NoError(t, err)
	t.Run("a rerun copies nothing and changes nothing", func(t *testing.T) {
		require.Equal(t, before, snapshot())
		require.Contains(t, strings.Join(notices, "\n"), "0 of 0 selected Catalog covers copied")
	})
}

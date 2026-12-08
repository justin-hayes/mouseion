//go:build integration

package persistence

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// dropOPDSCatalogStructureMigration drops the retired OPDS connection, Catalog
// index and sync status tables (ticket #3163).
const dropOPDSCatalogStructureMigration uint = 128

// TestDropOPDSCatalogStructureKeepsLearnerData builds a database before the
// drop with Books, aliases, preparation failures, covers and membership, then
// proves the drop removes the three catalog tables and leaves everything else
// unchanged.
func TestDropOPDSCatalogStructureKeepsLearnerData(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, dropOPDSCatalogStructureMigration)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "drop-opds-structure-owner")
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Kept", Author: "Author",
		MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState:      domain.LanguageChosen, LanguageTag: "de",
	})
	require.NoError(t, err)
	// The new writers stopped filling book_membership, but this schema still
	// has it and the OPDS drop must leave its rows alone.
	_, err = pool.Exec(ctx, `INSERT INTO book_membership(owner_id, book_id, state, activated_at) VALUES ($1, $2, 'active', now())`, owner.ID, book.ID)
	require.NoError(t, err)
	err = seedAliasedBook(t, ctx, store, owner.ID, "kept-identifier", "Aliased", "Author", "de")
	require.NoError(t, err)
	require.NoError(t, store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
		OwnerID: owner.ID, BookID: book.ID,
		Stage: domain.BookPreparationStageEntry, Code: domain.BookPreparationCodeCatalogEntryMissing,
	}))
	require.NoError(t, savePushedCover(ctx, store.queries(), owner.ID, book.ID, &domain.PushedCover{
		MediaType: "image/png", ContentHash: "kept-cover", Bytes: []byte("cover"), Width: 2, Height: 3,
	}))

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
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.owner_id, t.book_id, t.alias_type, t.value), '')) FROM book_aliases t`,
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.owner_id, t.book_id), '')) FROM book_preparation_failures t`,
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.owner_id, t.book_id), '')) FROM book_membership t`,
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.owner_id, t.id), '')) FROM study_progress t`,
			`SELECT count(*)::text || md5(coalesce(string_agg(t::text, '' ORDER BY t.owner_id, t.book_id), '')) FROM book_cover_states t`,
		} {
			var value string
			require.NoError(t, pool.QueryRow(ctx, query).Scan(&value))
			out = append(out, value)
		}
		return strings.Join(out, "|")
	}
	require.NotZero(t, count(`SELECT count(*) FROM books`))
	require.NotZero(t, count(`SELECT count(*) FROM book_aliases`))
	require.NotZero(t, count(`SELECT count(*) FROM book_preparation_failures`))
	require.NotZero(t, count(`SELECT count(*) FROM book_membership`))
	before := fingerprint()
	coverBefore, err := store.GetBookCover(ctx, owner.ID, book.ID)
	require.NoError(t, err)
	require.Equal(t, domain.BookCoverAvailable, coverBefore.State)

	moveApplicationMigrationsTo(t, databaseURL, dropOPDSCatalogStructureMigration)

	for _, table := range []string{"opds_connections", "catalogue_entries", "catalogue_sync_status"} {
		t.Run(table+" is gone", func(t *testing.T) {
			var regclass string
			require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(to_regclass('public.`+table+`')::text, '')`).Scan(&regclass))
			require.Empty(t, regclass, table+" still exists")
		})
	}
	t.Run("Books, aliases, preparation failures, membership, Study progress and covers are unchanged", func(t *testing.T) {
		require.Equal(t, before, fingerprint())
		coverAfter, err := store.GetBookCover(ctx, owner.ID, book.ID)
		require.NoError(t, err)
		require.Equal(t, coverBefore, coverAfter)
	})
}

// TestDropOPDSCatalogStructureRefusesSurvivingRows proves the guard: a row in
// any of the three tables raises and leaves the pre-migration schema and data
// unchanged. Each case gets its own database because a failed migration leaves
// the version dirty.
func TestDropOPDSCatalogStructureRefusesSurvivingRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	count := func(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
		t.Helper()
		var n int
		require.NoError(t, pool.QueryRow(ctx, query, args...).Scan(&n))
		return n
	}

	run := func(t *testing.T, want string, seed func(pool *pgxpool.Pool, owner string, connection testConnection), verify func(pool *pgxpool.Pool, owner string, connection testConnection)) {
		t.Helper()
		databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
			return migrateApplicationBefore(url, dropOPDSCatalogStructureMigration)
		})
		store := openIntegrationStore(t, ctx, databaseURL)
		owner, err := store.CreateUser(ctx, "drop-opds-structure-guard-owner")
		require.NoError(t, err)
		connection := insertTestConnection(t, ctx, pool, owner.ID, "Catalog")
		seed(pool, owner.ID, connection)

		err = migrateApplicationTo(databaseURL, dropOPDSCatalogStructureMigration)
		require.ErrorContains(t, err, want, "the guard refuses to drop a table that still has rows")

		for _, table := range []string{"opds_connections", "catalogue_entries", "catalogue_sync_status"} {
			t.Run(table+" was not dropped", func(t *testing.T) {
				var regclass string
				require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(to_regclass('public.`+table+`')::text, '')`).Scan(&regclass))
				require.NotEmpty(t, regclass, table+" was dropped by the failed migration")
			})
		}
		verify(pool, owner.ID, connection)
	}

	t.Run("an OPDS connection remains", func(t *testing.T) {
		run(t, "OPDS connections remain", func(pool *pgxpool.Pool, _ string, _ testConnection) {}, func(pool *pgxpool.Pool, _ string, _ testConnection) {
			require.Equal(t, 1, count(t, pool, `SELECT count(*) FROM opds_connections`))
			require.Zero(t, count(t, pool, `SELECT count(*) FROM catalogue_entries`))
			require.Zero(t, count(t, pool, `SELECT count(*) FROM catalogue_sync_status`))
		})
	})

	t.Run("a Catalog index entry remains", func(t *testing.T) {
		run(t, "Catalog index entries remain", func(pool *pgxpool.Pool, _ string, connection testConnection) {
			_, err := pool.Exec(ctx, `
				INSERT INTO catalogue_entries(connection_id, entry_identifier, title, author, language_tag, epub_href, last_seen_sync)
				VALUES($1, 'entry-1', 'Title', 'Author', 'de', 'https://c.example/a.epub', now())`, connection.ID)
			require.NoError(t, err)
		}, func(pool *pgxpool.Pool, _ string, _ testConnection) {
			require.Equal(t, 1, count(t, pool, `SELECT count(*) FROM catalogue_entries`))
		})
	})

	t.Run("a sync status remains", func(t *testing.T) {
		run(t, "sync statuses remain", func(pool *pgxpool.Pool, owner string, connection testConnection) {
			_, err := pool.Exec(ctx, `
				INSERT INTO catalogue_sync_status(owner_id, connection_id, state)
				VALUES($1, $2, 'synced')`, owner, connection.ID)
			require.NoError(t, err)
		}, func(pool *pgxpool.Pool, _ string, _ testConnection) {
			require.Equal(t, 1, count(t, pool, `SELECT count(*) FROM catalogue_sync_status`))
		})
	})
}

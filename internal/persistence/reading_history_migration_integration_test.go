//go:build integration

package persistence

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadingHistoryBackfillPreservesOwnerLanguageAndKnownState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresAtWithRiver(t, ctx, 3)
	store := openIntegrationStore(t, ctx, databaseURL)

	// Start at version 3 so this test exercises the shipped backfill and
	// cleanup migrations rather than reproducing their SQL. The disposition
	// backfill is a later successor and must not run before the legacy state
	// is seeded.
	owner, err := store.CreateUser(ctx, "history-migration-owner")
	require.NoError(t, err)
	otherOwner, err := store.CreateUser(ctx, "history-migration-other")
	require.NoError(t, err)
	finishedBook := insertLegacyBook(t, ctx, store, owner.ID, "Migrated finished book", "de")
	activeBook := insertLegacyBook(t, ctx, store, owner.ID, "Unfinished Italian book", "it")
	otherBook := insertLegacyBook(t, ctx, store, otherOwner.ID, "Other owner's book", "de")
	completedAt := time.Date(2026, time.January, 20, 12, 0, 0, 0, time.UTC)
	_, err = pool.Exec(ctx, `INSERT INTO reading_journeys(owner_id, language) VALUES ($1, 'de'), ($1, 'it'), ($2, 'de')`, owner.ID, otherOwner.ID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO reading_journey_membership(owner_id, language, book_id, position) VALUES ($1, 'de', $3, 1), ($1, 'it', $4, 1), ($2, 'de', $5, 1)`, owner.ID, otherOwner.ID, finishedBook.ID, activeBook.ID, otherBook.ID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO primary_goals(owner_id, language, book_id, reading_finished_at) VALUES ($1, 'de', $3, $6), ($1, 'it', $4, NULL), ($2, 'de', $5, NULL)`, owner.ID, otherOwner.ID, finishedBook.ID, activeBook.ID, otherBook.ID, completedAt)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO known_vocabulary(owner_id, language, canonical_lemma, upos) VALUES ($1, 'de', 'Haus', 'NOUN')`, owner.ID)
	require.NoError(t, err)

	moveApplicationMigrationsTo(t, databaseURL, 5)
	forceApplicationMigration(t, databaseURL, 4)
	moveApplicationMigrationsTo(t, databaseURL, 5)
	moveApplicationMigrationsTo(t, databaseURL, 10)
	var historyCount int
	var migratedAt time.Time
	err = pool.QueryRow(ctx, `SELECT count(*), max(completed_at) FROM reading_history WHERE owner_id=$1`, owner.ID).Scan(&historyCount, &migratedAt)
	require.NoError(t, err)
	assert.Equal(t, 1, historyCount)
	assert.True(t, completedAt.Equal(migratedAt), "completion timestamp changed: got %s want %s", migratedAt, completedAt)
	// The legacy Known row has no Reading-completion provenance, so the history
	// backfill must leave it alone. The later cleanup migration (34) is what
	// deletes it, so assert that the backfill preserved it here, before the
	// current schema is restored.
	var legacyKnownCount int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM known_vocabulary WHERE owner_id=$1 AND language='de'`, owner.ID).Scan(&legacyKnownCount))
	assert.Equal(t, 1, legacyKnownCount, "backfill changed Known vocabulary")
	// The historical assertions above stop at version 10. Restore the current
	// schema before exercising the current persistence methods below.
	// Set Aside is retired and migration 33 refuses legacy rows rather than
	// converting them, so retire the ones this historical backfill created.
	moveApplicationMigrationsTo(t, databaseURL, 32)
	_, err = pool.Exec(ctx, `UPDATE book_dispositions SET disposition='inbox' WHERE disposition='set_aside'`)
	require.NoError(t, err)
	// Migration 34 is the cleanup that deletes the provenance-less legacy Known
	// row. Assert it while the Known table still exists; migration 122 drops the
	// table later.
	moveApplicationMigrationsTo(t, databaseURL, 34)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM known_vocabulary WHERE owner_id=$1 AND language='de'`, owner.ID).Scan(&legacyKnownCount))
	assert.Zero(t, legacyKnownCount, "migration 34 must delete the provenance-less legacy Known row")
	migrateApplicationMigrationsToLatest(t, databaseURL)
	// The retired Goal roles seed no projected reading.
	assert.Empty(t, projectionCurrentBook(t, ctx, store, owner.ID))
	assert.Empty(t, projectionCurrentBook(t, ctx, store, otherOwner.ID))
	finishedDetail, err := store.GetBookDetail(ctx, owner.ID, finishedBook.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketRead, finishedDetail.WorkflowBucket(), "finished Book changed during history backfill")
}

// insertLegacyBook seeds the pre-author schema used by migration backfill
// scenarios. The current application write path intentionally targets the
// latest schema and cannot create rows while those tests are rolled back. The
// membership row is written only where the table still exists, so scenarios
// that run at the latest schema can share the helper.
func insertLegacyBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, title, language string) domain.Book {
	t.Helper()
	var bookID string
	// Migration 146 drops books.language_state, so a scenario at the latest
	// schema must not name it; the store's own writers stopped writing it too.
	if bookLanguageStateColumn(t, ctx, store.Pool()) {
		err := store.Pool().QueryRow(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_state, language_tag) VALUES ($1, $2, $3, 'chosen', $4) RETURNING id::text`, owner, title, domain.MetadataProvenanceCatalogueSync, language).Scan(&bookID)
		require.NoError(t, err)
	} else {
		err := store.Pool().QueryRow(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_tag) VALUES ($1, $2, $3, $4) RETURNING id::text`, owner, title, domain.MetadataProvenanceCatalogueSync, language).Scan(&bookID)
		require.NoError(t, err)
	}
	var membershipTable bool
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT to_regclass('public.book_membership') IS NOT NULL`).Scan(&membershipTable))
	if membershipTable {
		insertLegacyActiveMembership(t, ctx, store.Pool(), owner, bookID)
	}
	return domain.Book{ID: bookID, OwnerID: owner, Title: title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: language}
}

// bookLanguageStateColumn reports whether the schema still has the retired
// books.language_state column (before migration 146).
func bookLanguageStateColumn(t *testing.T, ctx context.Context, pool *pgxpool.Pool) bool {
	t.Helper()
	var present bool
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM information_schema.columns
			WHERE table_schema='public' AND table_name='books' AND column_name='language_state'
		)`).Scan(&present))
	return present
}

// addMatchedConventionSnapshotColumns adds the matched convention columns
// migration 167 introduces while a migration test seeds through the current
// store against an older schema. Callers that later run migration 167 must drop
// them first so the migration's own additions succeed.
func addMatchedConventionSnapshotColumns(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(ctx, `ALTER TABLE public.source_material_unit_snapshots
ADD COLUMN matched_convention_identity text, ADD COLUMN matched_convention_version integer`)
	require.NoError(t, err)
}

// addConventionAncillaryUnitColumn adds the convention_ancillary column
// migration 170 introduces while a migration-era test seeds or reads through
// the current store against an older schema.
func addConventionAncillaryUnitColumn(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(ctx, `ALTER TABLE public.source_material_units
ADD COLUMN convention_ancillary boolean NOT NULL DEFAULT false`)
	require.NoError(t, err)
}

// addLibraryFileMainTextConfirmationColumn adds the main_text_confirmed_at
// column migration 172 introduces while a migration-era test seeds or reads
// through the current store against an older schema.
func addLibraryFileMainTextConfirmationColumn(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(ctx, `ALTER TABLE public.library_files
ADD COLUMN main_text_confirmed_at timestamptz NULL`)
	require.NoError(t, err)
}

func dropMatchedConventionSnapshotColumns(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(ctx, `ALTER TABLE public.source_material_unit_snapshots
DROP COLUMN matched_convention_identity, DROP COLUMN matched_convention_version`)
	require.NoError(t, err)
}

// defaultRetiredBookLanguageState gives books.language_state the default a
// pre-drop writer had, for a migration test that rewinds to a schema before
// migration 146 and then seeds a Book through the store. The store's InsertBook
// targets the latest schema and names no language_state, so the old NOT NULL
// column would reject the row. It is a no-op once the column is gone, and
// migration 146 drops the column anyway, so the default never reaches a live
// schema.
func defaultRetiredBookLanguageState(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	if !bookLanguageStateColumn(t, ctx, pool) {
		return
	}
	_, err := pool.Exec(ctx, `ALTER TABLE public.books ALTER COLUMN language_state SET DEFAULT 'chosen'`)
	require.NoError(t, err)
}

func moveApplicationMigrationsTo(t *testing.T, databaseURL string, version uint) {
	t.Helper()
	require.NoError(t, migrateApplicationTo(databaseURL, version))
}

// postgresBefore returns a test database holding the application schema before
// migration version. Tests that name the same version share one template.
func postgresBefore(t *testing.T, ctx context.Context, version uint) (string, *pgxpool.Pool) {
	t.Helper()
	return testutil.PostgresAt(t, ctx, fmt.Sprintf("application before migration %06d", version),
		func(url string) error { return migrateApplicationBefore(url, version) })
}

// postgresAt returns a test database holding the application schema through
// migration version. Tests that name the same version share one template.
func postgresAt(t *testing.T, ctx context.Context, version uint) (string, *pgxpool.Pool) {
	t.Helper()
	return testutil.PostgresAt(t, ctx, fmt.Sprintf("application through migration %06d", version),
		func(url string) error { return migrateApplicationTo(url, version) })
}

// postgresAtWithRiver is postgresAt for a test whose store reads reach River's
// schema (an EPUB acquisition status, say) while the application schema is at
// an older version. The template stays application-only, so tests at the same
// version share it; each caller applies River's own migrations to its clone.
func postgresAtWithRiver(t *testing.T, ctx context.Context, version uint) (string, *pgxpool.Pool) {
	t.Helper()
	databaseURL, pool := postgresAt(t, ctx, version)
	require.NoError(t, migrateRiver(databaseURL))
	return databaseURL, pool
}

// migrateApplicationBefore builds a database at the highest embedded migration
// version below version, so a test does not assume migration versions are
// contiguous. It returns an error so it can also be a testutil.Postgres setup
// function.
func migrateApplicationBefore(databaseURL string, version uint) error {
	source, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return err
	}
	previous, err := source.Prev(version)
	closeErr := source.Close()
	if err != nil {
		return errors.Join(fmt.Errorf("find the migration before %d: %w", version, err), closeErr)
	}
	if closeErr != nil {
		return closeErr
	}
	return migrateApplicationTo(databaseURL, previous)
}

// migrateApplicationTo builds a database at one migration version. It returns
// an error so it can also be a testutil.Postgres setup function.
func migrateApplicationTo(databaseURL string, version uint) (err error) {
	source, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return err
	}
	migrator, err := migrate.NewWithSourceInstance("iofs", source, databaseURL)
	if err != nil {
		return err
	}
	defer func() {
		sourceErr, databaseErr := migrator.Close()
		err = errors.Join(err, sourceErr, databaseErr)
	}()
	return migrator.Migrate(version)
}

func migrateApplicationMigrationsToLatest(t *testing.T, databaseURL string) {
	t.Helper()
	source, err := iofs.New(migrations.FS, ".")
	require.NoError(t, err)
	migrator, err := migrate.NewWithSourceInstance("iofs", source, databaseURL)
	require.NoError(t, err)
	err = migrator.Up()
	sourceErr, databaseErr := migrator.Close()
	require.NoError(t, err)
	require.NoError(t, sourceErr)
	require.NoError(t, databaseErr)
}

func forceApplicationMigration(t *testing.T, databaseURL string, version int) {
	t.Helper()
	source, err := iofs.New(migrations.FS, ".")
	require.NoError(t, err)
	migrator, err := migrate.NewWithSourceInstance("iofs", source, databaseURL)
	require.NoError(t, err)
	err = migrator.Force(version)
	sourceErr, databaseErr := migrator.Close()
	require.NoError(t, err)
	require.NoError(t, sourceErr)
	require.NoError(t, databaseErr)
}

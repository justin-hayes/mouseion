//go:build integration

package persistence

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const stopCatalogueSyncMigration = 110

var (
	catalogueSyncJobKinds = []string{"catalogue_sync", "catalog_entry_cover"}
	catalogueLiveStates   = []string{"available", "pending", "running", "retryable", "scheduled"}
	catalogueFinalStates  = []string{"completed", "cancelled", "discarded"}
)

func countRiverJobs(t *testing.T, ctx context.Context, pool *pgxpool.Pool, kinds, states []string) int {
	t.Helper()
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = ANY($1) AND state::text = ANY($2)`, kinds, states).Scan(&count))
	return count
}

// TestStopCatalogueSyncMigrationDiscardsQueuedJobs seeds both retired kinds in
// every state next to an unrelated kind, runs migration 110, and proves it
// leaves no pending job of either kind, keeps history and other kinds, and
// changes nothing when its statement runs again.
func TestStopCatalogueSyncMigrationDiscardsQueuedJobs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.PostgresAt(t, ctx, fmt.Sprintf("application before migration %06d, then River schema", stopCatalogueSyncMigration), func(url string) error {
		if err := migrateApplicationBefore(url, stopCatalogueSyncMigration); err != nil {
			return err
		}
		riverPool, err := pgxpool.New(ctx, url)
		if err != nil {
			return err
		}
		defer riverPool.Close()
		migrator, err := rivermigrate.New(riverpgxv5.New(riverPool), nil)
		if err != nil {
			return err
		}
		_, err = migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
		return err
	})

	insert := func(kind, state string) {
		finalized := "NULL"
		if state == "completed" || state == "cancelled" || state == "discarded" {
			finalized = "now()"
		}
		_, err := pool.Exec(ctx, `INSERT INTO river_job(kind, state, args, max_attempts, queue, finalized_at) VALUES ($1, $2::river_job_state, '{}', 3, 'catalogue_sync', `+finalized+`)`, kind, state)
		require.NoError(t, err)
	}
	for _, kind := range catalogueSyncJobKinds {
		for _, state := range append(append([]string{}, catalogueLiveStates...), catalogueFinalStates...) {
			insert(kind, state)
		}
	}
	for _, state := range catalogueLiveStates {
		insert("epub_acquisition", state)
	}

	moveApplicationMigrationsTo(t, databaseURL, stopCatalogueSyncMigration)

	assert.Zero(t, countRiverJobs(t, ctx, pool, catalogueSyncJobKinds, catalogueLiveStates), "a queued job of a retired kind survived")
	assert.Equal(t, len(catalogueSyncJobKinds)*len(catalogueFinalStates), countRiverJobs(t, ctx, pool, catalogueSyncJobKinds, catalogueFinalStates), "queue history must stay")
	assert.Equal(t, len(catalogueLiveStates), countRiverJobs(t, ctx, pool, []string{"epub_acquisition"}, append(append([]string{}, catalogueLiveStates...), catalogueFinalStates...)), "another kind must stay untouched")

	t.Run("a rerun changes nothing", func(t *testing.T) {
		up, err := migrations.FS.ReadFile("000110_stop_catalogue_sync.up.sql")
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(up))
		require.NoError(t, err)
		assert.Zero(t, countRiverJobs(t, ctx, pool, catalogueSyncJobKinds, catalogueLiveStates))
		assert.Equal(t, len(catalogueSyncJobKinds)*len(catalogueFinalStates), countRiverJobs(t, ctx, pool, catalogueSyncJobKinds, catalogueFinalStates))
		assert.Equal(t, len(catalogueLiveStates), countRiverJobs(t, ctx, pool, []string{"epub_acquisition"}, catalogueLiveStates))
	})
}

// TestStopCatalogueSyncMigrationSucceedsBeforeRiverSchemaExists covers a fresh
// install, where application migrations run before River creates its tables.
func TestStopCatalogueSyncMigrationSucceedsBeforeRiverSchemaExists(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := postgresBefore(t, ctx, stopCatalogueSyncMigration)
	moveApplicationMigrationsTo(t, databaseURL, stopCatalogueSyncMigration)
}

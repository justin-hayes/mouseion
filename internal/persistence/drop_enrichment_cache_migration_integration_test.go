//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

const dropEnrichmentCacheMigration = 137

// TestDropEnrichmentCacheRemovesTableTriggerAndFunction holds #3339: the
// retired external cache has no consumer, so the migration removes its table,
// immutability trigger and trigger function. The development down migration
// recreates only the empty shape.
func TestDropEnrichmentCacheRemovesTableTriggerAndFunction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, Migrate)

	objects := func(t *testing.T) (table, function, trigger bool) {
		t.Helper()
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT to_regclass('public.enrichment_cache') IS NOT NULL,
			       to_regprocedure('public.reject_enrichment_cache_mutation()') IS NOT NULL,
			       EXISTS (SELECT 1 FROM pg_trigger WHERE tgname = 'enrichment_cache_immutable')`).
			Scan(&table, &function, &trigger))
		return table, function, trigger
	}

	checkObjects := func(t *testing.T, wantPresent bool) {
		t.Helper()
		table, function, trigger := objects(t)
		t.Run("the table", func(t *testing.T) {
			require.Equal(t, wantPresent, table, "enrichment_cache presence")
		})
		t.Run("the trigger", func(t *testing.T) {
			require.Equal(t, wantPresent, trigger, "enrichment_cache_immutable presence")
		})
		t.Run("the trigger function", func(t *testing.T) {
			require.Equal(t, wantPresent, function, "reject_enrichment_cache_mutation presence")
		})
	}

	t.Run("the drop removes the cache objects", func(t *testing.T) {
		checkObjects(t, false)
	})

	// Rehearse the development down migration, then apply the drop again.
	moveApplicationMigrationsTo(t, databaseURL, dropEnrichmentCacheMigration-1)

	t.Run("the down migration recreates the cache objects", func(t *testing.T) {
		checkObjects(t, true)
	})

	t.Run("the down migration recreates the current table shape", func(t *testing.T) {
		var columns int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'enrichment_cache'
			  AND column_name IN ('item_kind', 'meaning_evidence_hash', 'sentence_translation_targets')`).Scan(&columns))
		require.Equal(t, 3, columns, "the down migration did not recreate the current table shape")
	})

	moveApplicationMigrationsTo(t, databaseURL, dropEnrichmentCacheMigration)

	t.Run("the drop removes the recreated cache objects", func(t *testing.T) {
		checkObjects(t, false)
	})
}

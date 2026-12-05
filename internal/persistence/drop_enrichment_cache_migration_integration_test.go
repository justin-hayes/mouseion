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

	t.Run("the drop removes the table, trigger and trigger function", func(t *testing.T) {
		table, function, trigger := objects(t)
		require.False(t, table, "enrichment_cache survived the drop")
		require.False(t, function, "reject_enrichment_cache_mutation survived the drop")
		require.False(t, trigger, "enrichment_cache_immutable survived the drop")
	})

	// Rehearse the development down migration, then apply the drop again.
	moveApplicationMigrationsTo(t, databaseURL, dropEnrichmentCacheMigration-1)

	t.Run("the down migration recreates the table, trigger and trigger function", func(t *testing.T) {
		table, function, trigger := objects(t)
		require.True(t, table, "the down migration did not recreate enrichment_cache")
		require.True(t, function, "the down migration did not recreate reject_enrichment_cache_mutation")
		require.True(t, trigger, "the down migration did not recreate enrichment_cache_immutable")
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

	t.Run("the drop removes the recreated objects again", func(t *testing.T) {
		table, function, trigger := objects(t)
		require.False(t, table, "enrichment_cache survived the second drop")
		require.False(t, function, "reject_enrichment_cache_mutation survived the second drop")
		require.False(t, trigger, "enrichment_cache_immutable survived the second drop")
	})
}

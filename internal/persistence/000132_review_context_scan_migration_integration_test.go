//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// reviewContextScanMigration adds the Review-context scan table (ADR 0157 §9,
// ticket #3289).
const reviewContextScanMigration uint = 132

func TestReviewContextScanMigrationAddsTheScanTable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, reviewContextScanMigration)
	})

	t.Run("the scan table is not there before the migration", func(t *testing.T) {
		var table string
		require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(to_regclass('public.study_review_context_scan')::text, '')`).Scan(&table))
		assert.Empty(t, table)
	})

	moveApplicationMigrationsTo(t, databaseURL, reviewContextScanMigration)

	t.Run("the scan table exists with the Fluency scan shape", func(t *testing.T) {
		for _, column := range []string{"owner_id", "progress_id", "exhausted_at"} {
			var nullable string
			require.NoError(t, pool.QueryRow(ctx, `SELECT is_nullable FROM information_schema.columns WHERE table_schema='public' AND table_name='study_review_context_scan' AND column_name=$1`, column).Scan(&nullable))
			assert.Equal(t, "NO", nullable, column)
		}
		var key string
		require.NoError(t, pool.QueryRow(ctx, `
SELECT string_agg(a.attname, ',' ORDER BY a.attnum)
  FROM pg_constraint c
  JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
 WHERE c.conrelid = 'public.study_review_context_scan'::regclass AND c.contype = 'p'`).Scan(&key))
		assert.Equal(t, "owner_id,progress_id", key)
	})

	t.Run("a word has one scan, replaced by a newer one", func(t *testing.T) {
		owner := insertMigrationUser(t, ctx, pool, "review-context-scan-owner")
		material := insertMigrationMaterial(t, ctx, pool, owner, "haus")
		progress := insertMigrationProgress(t, ctx, pool, owner, material, "haus")
		_, err := pool.Exec(ctx, `INSERT INTO study_review_context_scan (owner_id, progress_id, exhausted_at) VALUES ($1, $2, now())`, owner, progress)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO study_review_context_scan (owner_id, progress_id, exhausted_at) VALUES ($1, $2, now())`, owner, progress)
		require.Error(t, err, "a word has one scan record")
		_, err = pool.Exec(ctx, `UPDATE study_review_context_scan SET exhausted_at = now() + interval '1 minute' WHERE owner_id=$1 AND progress_id=$2`, owner, progress)
		require.NoError(t, err, "a later scan replaces the time")
	})

	t.Run("a scan needs a word and is removed with it", func(t *testing.T) {
		owner := insertMigrationUser(t, ctx, pool, "review-context-scan-progress-cascade")
		material := insertMigrationMaterial(t, ctx, pool, owner, "haus")
		progress := insertMigrationProgress(t, ctx, pool, owner, material, "haus")
		_, err := pool.Exec(ctx, `INSERT INTO study_review_context_scan (owner_id, progress_id, exhausted_at) VALUES ($1, gen_random_uuid(), now())`, owner)
		require.Error(t, err, "a scan must name the owner's word")

		_, err = pool.Exec(ctx, `INSERT INTO study_review_context_scan (owner_id, progress_id, exhausted_at) VALUES ($1, $2, now())`, owner, progress)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `DELETE FROM study_progress WHERE owner_id=$1 AND id=$2`, owner, progress)
		require.NoError(t, err)
		var scans int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_review_context_scan WHERE owner_id=$1`, owner).Scan(&scans))
		assert.Zero(t, scans, "a removed word takes its scan with it")
	})

	t.Run("a scan is removed with its owner", func(t *testing.T) {
		owner := insertMigrationUser(t, ctx, pool, "review-context-scan-owner-cascade")
		material := insertMigrationMaterial(t, ctx, pool, owner, "haus")
		progress := insertMigrationProgress(t, ctx, pool, owner, material, "haus")
		_, err := pool.Exec(ctx, `INSERT INTO study_review_context_scan (owner_id, progress_id, exhausted_at) VALUES ($1, $2, now())`, owner, progress)
		require.NoError(t, err)

		_, err = pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, owner)
		require.NoError(t, err)
		var scans int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_review_context_scan WHERE owner_id=$1`, owner).Scan(&scans))
		assert.Zero(t, scans, "a removed owner takes their scans with them")
	})
}

//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dropStudyBatchLedgerMigration drops the retired per-day New-word batch ledger
// (ADR 0193 §11, ticket #4120).
const dropStudyBatchLedgerMigration uint = 160

// TestDropStudyBatchLedgerMigration holds the retirement of the ledger: the
// migration drops the table and the other Study tables survive, while the down
// script recreates the empty table at the shape migrations 69 and 70 left it
// without restoring any ledger rows.
func TestDropStudyBatchLedgerMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresAt(t, ctx, dropStudyBatchLedgerMigration-1)
	owner := insertMigrationUser(t, ctx, pool, "drop-study-batch-ledger-owner")

	var table string
	require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(to_regclass('public.study_batch_ledger')::text, '')`).Scan(&table))
	require.NotEmpty(t, table, "the ledger exists before the migration")
	_, err := pool.Exec(ctx, `
		INSERT INTO study_batch_ledger (owner_id, language, study_day, batches_taken, batches_declined, batches_offered)
		VALUES ($1, 'de', current_date, 1, 1, 2)`, owner)
	require.NoError(t, err)

	moveApplicationMigrationsTo(t, databaseURL, dropStudyBatchLedgerMigration)

	t.Run("the ledger table is dropped", func(t *testing.T) {
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.study_batch_ledger') IS NOT NULL`).Scan(&present))
		assert.False(t, present, "study_batch_ledger survived the drop migration")
	})

	t.Run("the other Study tables survive", func(t *testing.T) {
		for _, table := range []string{
			"study_progress", "study_material", "study_review_log", "study_already_known_event",
			"study_report", "study_discard", "study_language_setting",
			"study_day_plan", "study_day_plan_item",
		} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
			assert.True(t, present, "%s was dropped with the batch ledger", table)
		}
	})

	t.Run("the down migration recreates the empty table", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, dropStudyBatchLedgerMigration-1)
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.study_batch_ledger') IS NOT NULL`).Scan(&present))
		require.True(t, present, "the down migration recreates study_batch_ledger")

		for _, column := range []string{
			"owner_id", "language", "study_day", "batches_taken", "batches_declined",
			"updated_at", "batches_offered",
		} {
			var nullable string
			require.NoError(t, pool.QueryRow(ctx, `
				SELECT is_nullable FROM information_schema.columns
				 WHERE table_schema='public' AND table_name='study_batch_ledger' AND column_name=$1`, column).Scan(&nullable))
			assert.Equal(t, "NO", nullable, column)
		}
		var key string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT string_agg(a.attname, ',' ORDER BY a.attnum)
			  FROM pg_constraint c
			  JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
			 WHERE c.conrelid = 'public.study_batch_ledger'::regclass AND c.contype = 'p'`).Scan(&key))
		assert.Equal(t, "owner_id,language,study_day", key)

		var rows int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_batch_ledger`).Scan(&rows))
		assert.Zero(t, rows, "the ledger's rows are not restored")

		_, err := pool.Exec(ctx, `
			INSERT INTO study_batch_ledger (owner_id, language, study_day, batches_taken, batches_declined, batches_offered)
			VALUES ($1, 'de', current_date, 1, 1, 1)`, owner)
		require.ErrorContains(t, err, "study_batch_ledger_offered_check")
		_, err = pool.Exec(ctx, `
			INSERT INTO study_batch_ledger (owner_id, language, study_day, batches_taken, batches_declined, batches_offered)
			VALUES ($1, 'de', current_date, 1, 1, 2)`, owner)
		require.NoError(t, err)
	})
}

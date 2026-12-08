//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyProductionMigration adds Production progress and its append-only review
// log (ADR 0166 decision 8, ticket #3506).
const studyProductionMigration uint = 145

func TestStudyProductionMigrationCreatesTheTablesAndTheirGuards(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, studyProductionMigration)
	})

	owner := insertMigrationUser(t, ctx, pool, "study-production-owner")
	material := insertMigrationMaterial(t, ctx, pool, owner)
	progress := insertMigrationProgress(t, ctx, pool, owner, material)

	moveApplicationMigrationsTo(t, databaseURL, studyProductionMigration)

	t.Run("both tables exist", func(t *testing.T) {
		for _, table := range []string{"study_production_progress", "study_production_review_log"} {
			var got string
			require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(to_regclass('public.'||$1)::text, '')`, table).Scan(&got))
			assert.Equal(t, table, got)
		}
	})

	production := insertProductionProgress(t, ctx, pool, owner, progress)
	logID := insertProductionLog(t, ctx, pool, owner, production, material)

	t.Run("a word has one Production progress", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
INSERT INTO study_production_progress (owner_id, progress_id, state, due)
VALUES ($1, $2, 'review', now())`, owner, progress)
		require.Error(t, err, "a second row for the word is refused")
	})
	t.Run("the grade is checked", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
INSERT INTO study_production_review_log (owner_id, production_id, material_id, grade, reviewed_at, study_day, state_before, state_after, context_kind)
VALUES ($1, $2, $3, 'hard', now(), current_date, '{"state":"review"}'::jsonb, '{"state":"review"}'::jsonb, 'introducing')`, owner, production, material)
		require.ErrorContains(t, err, "study_production_review_log_grade_check")
	})
	t.Run("a review-context row must name its context", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
INSERT INTO study_production_review_log (owner_id, production_id, material_id, grade, reviewed_at, study_day, state_before, state_after, context_kind)
VALUES ($1, $2, $3, 'got-it', now(), current_date, '{"state":"review"}'::jsonb, '{"state":"review"}'::jsonb, 'review-context')`, owner, production, material)
		require.ErrorContains(t, err, "study_production_review_log_context_check")
	})
	t.Run("an introducing row names no context", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
INSERT INTO study_production_review_log (owner_id, production_id, material_id, grade, reviewed_at, study_day, state_before, state_after, context_kind, review_context_id)
VALUES ($1, $2, $3, 'got-it', now(), current_date, '{"state":"review"}'::jsonb, '{"state":"review"}'::jsonb, 'introducing', gen_random_uuid())`, owner, production, material)
		require.ErrorContains(t, err, "study_production_review_log_context_check")
	})
	t.Run("the production log stays append-only", func(t *testing.T) {
		_, err := pool.Exec(ctx, `UPDATE study_production_review_log SET grade='again' WHERE owner_id=$1 AND id=$2`, owner, logID)
		require.ErrorContains(t, err, "append-only")
	})
	t.Run("Production progress is deleted with its Study progress", func(t *testing.T) {
		_, err := pool.Exec(ctx, `DELETE FROM study_progress WHERE owner_id=$1 AND id=$2`, owner, progress)
		require.NoError(t, err)
		var progressRows, logRows int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_production_progress WHERE owner_id=$1`, owner).Scan(&progressRows))
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_production_review_log WHERE owner_id=$1`, owner).Scan(&logRows))
		assert.Zero(t, progressRows, "the production row cascades with the word")
		assert.Zero(t, logRows, "its log cascades with it")
	})

	t.Run("the down migration drops both tables", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, studyProductionMigration-1)
		for _, table := range []string{"study_production_progress", "study_production_review_log"} {
			var got string
			require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(to_regclass('public.'||$1)::text, '')`, table).Scan(&got))
			assert.Empty(t, got)
		}
	})
}

func insertProductionProgress(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, progress string) string {
	t.Helper()
	var id string
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO study_production_progress (owner_id, progress_id, state, due, stability, difficulty, scheduled_days, reps, last_review)
VALUES ($1, $2, 'review', now(), 30, 5, 30, 1, now()) RETURNING id::text`, owner, progress).Scan(&id))
	return id
}

func insertProductionLog(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, production, material string) string {
	t.Helper()
	var id string
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO study_production_review_log (owner_id, production_id, material_id, grade, reviewed_at, study_day, state_before, state_after, context_kind)
VALUES ($1, $2, $3, 'got-it', now(), current_date, '{"state":"new"}'::jsonb, '{"state":"review"}'::jsonb, 'introducing')
RETURNING id::text`, owner, production, material).Scan(&id))
	return id
}

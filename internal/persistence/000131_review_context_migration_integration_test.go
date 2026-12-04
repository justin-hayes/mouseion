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

// reviewContextsMigration adds the Review-context table and the review log's two
// nullable context columns (ADR 0157 §13, ticket #3284).
const reviewContextsMigration uint = 131

func TestReviewContextMigrationKeepsOldReviewRowsAndRecordsNewOnes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, reviewContextsMigration)
	})

	owner := insertMigrationUser(t, ctx, pool, "review-context-owner")
	material := insertMigrationMaterial(t, ctx, pool, owner, "haus")
	progress := insertMigrationProgress(t, ctx, pool, owner, material, "haus")
	oldReview := insertOldReviewLog(t, ctx, pool, owner, progress, material)

	moveApplicationMigrationsTo(t, databaseURL, reviewContextsMigration)

	t.Run("the Review-context table exists", func(t *testing.T) {
		var table string
		require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(to_regclass('public.study_review_context')::text, '')`).Scan(&table))
		assert.Equal(t, "study_review_context", table)
	})
	t.Run("the review log gains nullable context columns", func(t *testing.T) {
		for _, column := range []string{"context_kind", "review_context_id"} {
			var nullable string
			require.NoError(t, pool.QueryRow(ctx, `SELECT is_nullable FROM information_schema.columns WHERE table_schema='public' AND table_name='study_review_log' AND column_name=$1`, column).Scan(&nullable))
			assert.Equal(t, "YES", nullable, column)
		}
	})
	t.Run("an old review keeps its values and has NULL context columns", func(t *testing.T) {
		var grade, before, after, contextKind, contextID string
		require.NoError(t, pool.QueryRow(ctx, `SELECT grade, state_before::text, state_after::text, COALESCE(context_kind, ''), COALESCE(review_context_id::text, '') FROM study_review_log WHERE owner_id=$1 AND id=$2`, owner, oldReview).Scan(&grade, &before, &after, &contextKind, &contextID))
		assert.Equal(t, "got-it", grade)
		assert.JSONEq(t, `{"state":"review"}`, before)
		assert.JSONEq(t, `{"state":"review"}`, after)
		assert.Empty(t, contextKind)
		assert.Empty(t, contextID)
	})

	contextID := insertReviewContext(t, ctx, pool, owner, progress)
	t.Run("a new review records the kind and the Review context", func(t *testing.T) {
		var id string
		require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO study_review_log (owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after, context_kind, review_context_id)
VALUES ($1, $2, $3, 'got-it', now(), current_date, '{"state":"review"}'::jsonb, '{"state":"review"}'::jsonb, 'review-context', $4)
RETURNING id::text`, owner, progress, material, contextID).Scan(&id))
		var kind, gotContext string
		require.NoError(t, pool.QueryRow(ctx, `SELECT context_kind, review_context_id::text FROM study_review_log WHERE owner_id=$1 AND id=$2`, owner, id).Scan(&kind, &gotContext))
		assert.Equal(t, "review-context", kind)
		assert.Equal(t, contextID, gotContext)
	})
	t.Run("a review of the introducing sentence records the introducing kind", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
INSERT INTO study_review_log (owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after, context_kind)
VALUES ($1, $2, $3, 'again', now(), current_date, '{"state":"review"}'::jsonb, '{"state":"review"}'::jsonb, 'introducing')`, owner, progress, material)
		require.NoError(t, err)
	})
	t.Run("a review context occurrence is assessed once per word", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
INSERT INTO study_review_context (owner_id, progress_id, agreement, reason, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation, form_surface, form_features, form_split, ranking_step)
SELECT owner_id, progress_id, 'disagrees', 'different-meaning', book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation, form_surface, form_features, form_split, 4
  FROM study_review_context WHERE owner_id=$1 AND id=$2`, owner, contextID)
		require.Error(t, err, "the same occurrence is assessed once per word")
	})
	t.Run("the review log stays append-only", func(t *testing.T) {
		_, err := pool.Exec(ctx, `UPDATE study_review_log SET grade='again' WHERE owner_id=$1 AND id=$2`, owner, oldReview)
		require.ErrorContains(t, err, "append-only")
	})
}

func insertMigrationUser(t *testing.T, ctx context.Context, pool *pgxpool.Pool, name string) string {
	t.Helper()
	var id string
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO users (username) VALUES ($1) RETURNING id::text`, name).Scan(&id))
	return id
}

func insertMigrationMaterial(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, lemma string) string {
	t.Helper()
	var id string
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state)
VALUES ($1, 'de', $2, 'NOUN', 'pending') RETURNING id::text`, owner, lemma).Scan(&id))
	return id
}

func insertMigrationProgress(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, material, lemma string) string {
	t.Helper()
	var id string
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, scheduled_days)
VALUES ($1, 'de', $2, 'NOUN', $3, now(), 'a building', 'review', now(), 30) RETURNING id::text`, owner, lemma, material).Scan(&id))
	return id
}

func insertOldReviewLog(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, progress, material string) string {
	t.Helper()
	var id string
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO study_review_log (owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after)
VALUES ($1, $2, $3, 'got-it', timestamptz '2026-11-20 09:00+00', date '2026-11-20', '{"state":"review"}'::jsonb, '{"state":"review"}'::jsonb)
RETURNING id::text`, owner, progress, material).Scan(&id))
	return id
}

func insertReviewContext(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, progress string) string {
	t.Helper()
	var id string
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO study_review_context (owner_id, progress_id, agreement, reason, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation, form_surface, form_features, form_split, ranking_step)
VALUES ($1, $2, 'agrees', 'same-meaning', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 1, 1, 'Ein Haus.', 'Haus', 'a building', 'A house.', 'Haus', 'Case=Nom', false, 3)
RETURNING id::text`, owner, progress).Scan(&id))
	return id
}

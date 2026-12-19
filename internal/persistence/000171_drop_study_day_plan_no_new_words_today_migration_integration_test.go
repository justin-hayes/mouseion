//go:build integration

package persistence

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// dropStudyDayPlanNoNewWordsTodayMigration drops the retired daily-plan flag
// (ADR 0204 §5, ticket #4287).
const dropStudyDayPlanNoNewWordsTodayMigration uint = 171

// TestDropStudyDayPlanNoNewWordsTodayMigration holds the retirement of the
// daily plan's No new words today flag: the migration drops
// study_day_plan.no_new_words_today while plans and their entries survive, and
// the down script re-adds the column at its original shape with default false
// without restoring the former flag values.
func TestDropStudyDayPlanNoNewWordsTodayMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresAt(t, ctx, dropStudyDayPlanNoNewWordsTodayMigration-1)
	owner := insertMigrationUser(t, ctx, pool, "drop-study-day-plan-flag-owner")

	var planID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO study_day_plan (owner_id, language, study_day, no_new_words_today)
		VALUES ($1, 'de', CURRENT_DATE, true)
		RETURNING id::text`, owner).Scan(&planID))
	var itemID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO study_day_plan_item (owner_id, plan_id, position, kind, canonical_lemma, upos)
		VALUES ($1, $2, 0, 'review', 'wiese', 'NOUN')
		RETURNING id::text`, owner, planID).Scan(&itemID))

	column := func(t *testing.T) (dataType, nullable, defaultValue string, present bool) {
		t.Helper()
		err := pool.QueryRow(ctx, `
			SELECT data_type, is_nullable, COALESCE(column_default, '')
			FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'study_day_plan' AND column_name = 'no_new_words_today'`,
		).Scan(&dataType, &nullable, &defaultValue)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", "", false
		}
		require.NoError(t, err)
		return dataType, nullable, defaultValue, true
	}

	t.Run("the baseline column exists with its original shape", func(t *testing.T) {
		dataType, nullable, defaultValue, present := column(t)
		require.True(t, present)
		require.Equal(t, "boolean", dataType)
		require.Equal(t, "NO", nullable)
		require.Equal(t, "false", defaultValue)
	})
	t.Run("the seeded plan starts with the flag set", func(t *testing.T) {
		var flagged bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT no_new_words_today FROM study_day_plan WHERE id = $1`, planID).Scan(&flagged))
		require.True(t, flagged)
	})

	moveApplicationMigrationsTo(t, databaseURL, dropStudyDayPlanNoNewWordsTodayMigration)

	t.Run("the column is dropped", func(t *testing.T) {
		_, _, _, present := column(t)
		require.False(t, present, "study_day_plan.no_new_words_today survived the drop")
	})
	t.Run("the other plan columns are unchanged", func(t *testing.T) {
		var columns string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT string_agg(column_name, ',' ORDER BY ordinal_position)
			FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'study_day_plan'`).Scan(&columns))
		require.Equal(t, "id,owner_id,language,study_day,answer_count,created_at,started_at", columns)
	})
	t.Run("the plan row survives", func(t *testing.T) {
		var gotOwner, language string
		var answerCount int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT owner_id::text, language, answer_count
			FROM study_day_plan WHERE id = $1`, planID).Scan(&gotOwner, &language, &answerCount))
		require.Equal(t, owner, gotOwner)
		require.Equal(t, "de", language)
		require.Zero(t, answerCount)
	})
	t.Run("the plan entry survives", func(t *testing.T) {
		var gotItemID, lemma string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT id::text, canonical_lemma FROM study_day_plan_item
			WHERE owner_id = $1 AND plan_id = $2`, owner, planID).Scan(&gotItemID, &lemma))
		require.Equal(t, itemID, gotItemID)
		require.Equal(t, "wiese", lemma)
	})

	moveApplicationMigrationsTo(t, databaseURL, dropStudyDayPlanNoNewWordsTodayMigration-1)

	t.Run("the down migration restores the original shape", func(t *testing.T) {
		dataType, nullable, defaultValue, present := column(t)
		require.True(t, present)
		require.Equal(t, "boolean", dataType)
		require.Equal(t, "NO", nullable)
		require.Equal(t, "false", defaultValue)
	})
	t.Run("the former flag value is not restored", func(t *testing.T) {
		var flagged bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT no_new_words_today FROM study_day_plan WHERE id = $1`, planID).Scan(&flagged))
		require.False(t, flagged)
	})
	t.Run("a row inserted without the column receives the default", func(t *testing.T) {
		var newPlanID string
		require.NoError(t, pool.QueryRow(ctx, `
			INSERT INTO study_day_plan (owner_id, language, study_day)
			VALUES ($1, 'de', CURRENT_DATE + 1)
			RETURNING id::text`, owner).Scan(&newPlanID))
		var flagged bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT no_new_words_today FROM study_day_plan WHERE id = $1`, newPlanID).Scan(&flagged))
		require.False(t, flagged)
	})

	t.Run("running the up migration again drops the recreated column", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, dropStudyDayPlanNoNewWordsTodayMigration)
		t.Run("the recreated column is dropped", func(t *testing.T) {
			_, _, _, present := column(t)
			require.False(t, present, "study_day_plan.no_new_words_today survived the second drop")
		})
		t.Run("the second drop keeps the plan row and its entry", func(t *testing.T) {
			var plans, items int
			require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_day_plan WHERE owner_id = $1`, owner).Scan(&plans))
			require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_day_plan_item WHERE owner_id = $1 AND plan_id = $2`, owner, planID).Scan(&items))
			require.Equal(t, 2, plans)
			require.Equal(t, 1, items)
		})
	})
}

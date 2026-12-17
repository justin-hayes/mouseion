//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dropStudyScreeningNotYetMigration drops the retired Checklist Not-yet table
// (ADR 0197 §8, ticket #4174).
const dropStudyScreeningNotYetMigration uint = 164

// TestDropStudyScreeningNotYetMigration holds the retirement of the Not-yet
// table: the migration drops the table and its index while Already-known
// events and the other Study tables survive, and the down script recreates the
// empty table at its final 000150 shape without restoring any Not-yet answers.
func TestDropStudyScreeningNotYetMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresAt(t, ctx, dropStudyScreeningNotYetMigration-1)
	owner := insertMigrationUser(t, ctx, pool, "drop-study-screening-not-yet-owner")

	now := time.Now().UTC().Truncate(time.Second)
	var table string
	require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(to_regclass('public.study_screening_not_yet')::text, '')`).Scan(&table))
	require.NotEmpty(t, table, "the Not-yet table exists before the migration")
	_, err := pool.Exec(ctx, `
		INSERT INTO study_screening_not_yet (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, answered_at)
		VALUES ($1, 'word', 'de', 'wiese', 'NOUN', '', $2)`, owner, now)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
		                                       source, answered_at, study_day)
		VALUES ($1, 'word', 'de', 'baum', 'NOUN', '', 'priming', $2, CURRENT_DATE),
		       ($1, 'word', 'de', 'buch', 'NOUN', '', 'screening', $2, CURRENT_DATE)`, owner, now)
	require.NoError(t, err)

	moveApplicationMigrationsTo(t, databaseURL, dropStudyScreeningNotYetMigration)

	t.Run("the Not-yet table and its index are dropped", func(t *testing.T) {
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.study_screening_not_yet') IS NOT NULL`).Scan(&present))
		assert.False(t, present, "study_screening_not_yet survived the drop migration")
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.study_screening_not_yet_language_idx') IS NOT NULL`).Scan(&present))
		assert.False(t, present, "study_screening_not_yet_language_idx survived the drop migration")
	})

	t.Run("Already-known events survive with the screening source allowed", func(t *testing.T) {
		var priming, screening int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE source = 'priming'), count(*) FILTER (WHERE source = 'screening')
			  FROM study_already_known_event WHERE owner_id = $1`, owner).Scan(&priming, &screening))
		assert.Equal(t, 1, priming)
		assert.Equal(t, 1, screening)
	})

	t.Run("the other Study tables survive", func(t *testing.T) {
		for _, name := range []string{
			"study_progress", "study_material", "study_review_log", "study_already_known_event",
			"study_report", "study_discard", "study_language_setting",
			"study_day_plan", "study_day_plan_item",
		} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+name).Scan(&present))
			assert.True(t, present, "%s was dropped with study_screening_not_yet", name)
		}
	})

	t.Run("the down migration recreates the empty table and its indexes", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, dropStudyScreeningNotYetMigration-1)
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.study_screening_not_yet') IS NOT NULL`).Scan(&present))
		require.True(t, present, "the down migration recreates study_screening_not_yet")
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.study_screening_not_yet_language_idx') IS NOT NULL`).Scan(&present))
		assert.True(t, present, "the down migration recreates the language index")

		for _, column := range []string{
			"owner_id", "item_kind", "language", "canonical_lemma", "upos", "lexical_discriminator", "answered_at",
		} {
			var nullable string
			require.NoError(t, pool.QueryRow(ctx, `
				SELECT is_nullable FROM information_schema.columns
				 WHERE table_schema='public' AND table_name='study_screening_not_yet' AND column_name=$1`, column).Scan(&nullable))
			assert.Equal(t, "NO", nullable, column)
		}
		var key string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT string_agg(a.attname, ',' ORDER BY a.attnum)
			  FROM pg_constraint c
			  JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
			 WHERE c.conrelid = 'public.study_screening_not_yet'::regclass AND c.contype = 'p'`).Scan(&key))
		assert.Equal(t, "owner_id,item_kind,language,canonical_lemma,upos,lexical_discriminator", key)

		var rows int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_screening_not_yet`).Scan(&rows))
		assert.Zero(t, rows, "the Not-yet answers are not restored")

		for _, name := range []string{
			"study_screening_not_yet_pkey", "study_screening_not_yet_owner_fkey",
			"study_screening_not_yet_item_kind_check", "study_screening_not_yet_identity_check",
		} {
			var exists bool
			require.NoError(t, pool.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM pg_constraint
					 WHERE conrelid = 'public.study_screening_not_yet'::regclass AND conname = $1
				)`, name).Scan(&exists))
			assert.True(t, exists, "%s missing after the down migration", name)
		}

		_, err := pool.Exec(ctx, `
			INSERT INTO study_screening_not_yet (owner_id, language, canonical_lemma, upos, answered_at)
			VALUES ($1, 'de', 'wiese', '', $2)`, owner, now)
		require.ErrorContains(t, err, "study_screening_not_yet_identity_check")
		_, err = pool.Exec(ctx, `
			INSERT INTO study_screening_not_yet (owner_id, language, canonical_lemma, upos, answered_at)
			VALUES ('00000000-0000-0000-0000-000000000000', 'de', 'wiese', 'NOUN', $1)`, now)
		require.ErrorContains(t, err, "study_screening_not_yet_owner_fkey")

		_, err = pool.Exec(ctx, `
			INSERT INTO study_screening_not_yet (owner_id, language, canonical_lemma, upos, answered_at)
			VALUES ($1, 'de', 'wiese', 'NOUN', $2)`, owner, now)
		require.NoError(t, err)
	})

	t.Run("running the up migration again drops the recreated table", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, dropStudyScreeningNotYetMigration)
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.study_screening_not_yet') IS NOT NULL`).Scan(&present))
		assert.False(t, present, "study_screening_not_yet survived the second drop")
	})
}

//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyProductionChoiceMigration adds a learner's Production choice per word
// (ADR 0192 §5, ticket #4097).
const studyProductionChoiceMigration uint = 155

func TestStudyProductionChoiceMigrationCreatesTheTableAndItsGuards(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresBefore(t, ctx, studyProductionChoiceMigration)

	t.Run("the table is not there before the migration", func(t *testing.T) {
		var table string
		require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(to_regclass('public.study_production_choice')::text, '')`).Scan(&table))
		assert.Empty(t, table)
	})

	moveApplicationMigrationsTo(t, databaseURL, studyProductionChoiceMigration)

	t.Run("the table exists with the settled shape", func(t *testing.T) {
		for _, column := range []string{"id", "owner_id", "language", "canonical_lemma", "upos", "lexical_discriminator", "choice", "chosen_at", "created_at", "updated_at"} {
			var nullable string
			require.NoError(t, pool.QueryRow(ctx, `SELECT is_nullable FROM information_schema.columns WHERE table_schema='public' AND table_name='study_production_choice' AND column_name=$1`, column).Scan(&nullable))
			assert.Equal(t, "NO", nullable, column)
		}
		var key string
		require.NoError(t, pool.QueryRow(ctx, `
SELECT string_agg(a.attname, ',' ORDER BY a.attnum)
  FROM pg_constraint c
  JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
 WHERE c.conrelid = 'public.study_production_choice'::regclass AND c.contype = 'p'`).Scan(&key))
		assert.Equal(t, "id,owner_id", key)
	})

	owner := insertMigrationUser(t, ctx, pool, "study-production-choice-owner")
	insertChoice := func(owner, language, lemma, upos, discriminator, choice string) (string, error) {
		var id string
		err := pool.QueryRow(ctx, `
INSERT INTO study_production_choice (owner_id, language, canonical_lemma, upos, lexical_discriminator, choice, chosen_at)
VALUES ($1, $2, $3, $4, $5, $6, now())
RETURNING id::text`, owner, language, lemma, upos, discriminator, choice).Scan(&id)
		return id, err
	}

	t.Run("the identity must be nonblank", func(t *testing.T) {
		for _, tc := range []struct{ language, lemma, upos string }{
			{" ", "haus", "NOUN"},
			{"de", "", "NOUN"},
			{"de", "haus", " "},
		} {
			_, err := insertChoice(owner, tc.language, tc.lemma, tc.upos, "", "include")
			require.ErrorContains(t, err, "study_production_choice_identity_check", "%q %q %q", tc.language, tc.lemma, tc.upos)
		}
	})

	t.Run("the choice is checked", func(t *testing.T) {
		_, err := insertChoice(owner, "de", "haus", "NOUN", "", "maybe")
		require.ErrorContains(t, err, "study_production_choice_choice_check")
	})

	t.Run("a word has one choice and an upsert keeps the latest", func(t *testing.T) {
		firstID, err := insertChoice(owner, "de", "haus", "NOUN", "", "include")
		require.NoError(t, err)
		_, err = insertChoice(owner, "de", "haus", "NOUN", "", "exclude")
		require.Error(t, err, "a second row for the same identity is refused")

		var rows int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_production_choice WHERE owner_id=$1 AND language='de' AND canonical_lemma='haus' AND upos='NOUN' AND lexical_discriminator=''`, owner).Scan(&rows))
		assert.Equal(t, 1, rows)

		var sameID string
		require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO study_production_choice (owner_id, language, canonical_lemma, upos, lexical_discriminator, choice, chosen_at)
VALUES ($1, 'de', 'haus', 'NOUN', '', 'exclude', now())
ON CONFLICT (owner_id, language, canonical_lemma, upos, lexical_discriminator) DO UPDATE SET choice = EXCLUDED.choice, updated_at = GREATEST(clock_timestamp(), study_production_choice.updated_at + interval '1 microsecond')
RETURNING id::text`, owner).Scan(&sameID))
		assert.Equal(t, firstID, sameID, "the conflict updated the one row")
	})

	t.Run("a choice is removed with its owner", func(t *testing.T) {
		_, err := pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, owner)
		require.NoError(t, err)
		var rows int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_production_choice WHERE owner_id=$1`, owner).Scan(&rows))
		assert.Zero(t, rows, "the choice cascades with its owner")
	})

	t.Run("the down migration drops the table", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, studyProductionChoiceMigration-1)
		var table string
		require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(to_regclass('public.study_production_choice')::text, '')`).Scan(&table))
		assert.Empty(t, table)
	})
}

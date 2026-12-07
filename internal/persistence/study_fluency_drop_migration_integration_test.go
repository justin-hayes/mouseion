//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyFluencyDropMigration pins spec #3295's retirement of Fluency:
// migration 139 drops the three tables and the seed reference, every other
// learner fact survives, and the down script restores the empty tables.
func TestStudyFluencyDropMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationTo(url, 138)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "fluency-drop")
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Retained Book", MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState: domain.LanguageChosen, LanguageTag: "de",
	})
	require.NoError(t, err)

	var materialID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO study_material(owner_id, language, canonical_lemma, upos, state, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation)
		VALUES($1, 'de', 'haus', 'NOUN', 'ready', $2, gen_random_uuid(), gen_random_uuid(), 0, 0, 'Das Haus.', 'Haus', 'house', 'The house.')
		RETURNING id`, owner.ID, book.ID).Scan(&materialID))
	var progressID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO study_progress(owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, reps, scheduled_days)
		VALUES($1, 'de', 'haus', 'NOUN', $2, now(), 'house', 'review', now() + interval '20 days', 2, 30)
		RETURNING id`, owner.ID, materialID).Scan(&progressID))
	_, err = pool.Exec(ctx, `
		INSERT INTO study_review_log(owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after)
		VALUES($1, $2, $3, 'got-it', now(), current_date, '{}'::jsonb, '{}'::jsonb)`, owner.ID, progressID, materialID)
	require.NoError(t, err)
	// One row in each Fluency table, at the shape migrations 72–83 leave, and
	// a Review context seeded from the context, as #3438's pass wrote it.
	var fluencyContextID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO study_fluency_context(owner_id, progress_id, agreement, reason, book_id, analysis_run_id, corpus_id,
			sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation)
		VALUES($1, $2, 'agrees', 'same-meaning', $3, gen_random_uuid(), gen_random_uuid(), 0, 0, 'Das Haus.', 'Haus', 'house', 'The house.')
		RETURNING id`, owner.ID, progressID, book.ID).Scan(&fluencyContextID))
	_, err = pool.Exec(ctx, `
		INSERT INTO study_review_context(owner_id, progress_id, agreement, reason, book_id, analysis_run_id, corpus_id,
			sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation, ranking_step, seeded_from_fluency_context_id)
		VALUES($1, $2, 'agrees', 'same-meaning', $3, gen_random_uuid(), gen_random_uuid(), 0, 0, 'Das Haus.', 'Haus', 'house', 'The house.', 1, $4)`,
		owner.ID, progressID, book.ID, fluencyContextID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO study_discard(owner_id, language, canonical_lemma, upos, discarded_at)
		VALUES($1, 'de', 'weg', 'NOUN', now())`, owner.ID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO study_fluency_response(owner_id, context_id, response, responded_at)
		VALUES($1, $2, 'recognised', now())`, owner.ID, fluencyContextID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO study_fluency_scan(owner_id, progress_id, exhausted_at)
		VALUES($1, $2, now())`, owner.ID, progressID)
	require.NoError(t, err)

	collect := func(t *testing.T, query string) []string {
		t.Helper()
		rows, err := pool.Query(ctx, query)
		require.NoError(t, err)
		defer rows.Close()
		var out []string
		for rows.Next() {
			var row string
			require.NoError(t, rows.Scan(&row))
			out = append(out, row)
		}
		require.NoError(t, rows.Err())
		return out
	}
	// The columns are named rather than taken as `p::text`, so a later additive
	// or dropped column does not change what "survives" means.
	const progressQuery = `SELECT concat_ws('|', id::text, language, canonical_lemma, upos, item_kind, state,
		scheduled_days::text, reps::text, learned_meaning) FROM study_progress ORDER BY id`
	const materialQuery = `SELECT concat_ws('|', id::text, language, canonical_lemma, upos, state,
		COALESCE(book_id::text, ''), COALESCE(analysis_run_id::text, ''), COALESCE(corpus_id::text, ''),
		sentence_ordinal::text, token_ordinal::text, sentence, target_word, gloss, sentence_translation)
		FROM study_material ORDER BY id`
	const contextQuery = `SELECT concat_ws('|', id::text, progress_id::text, agreement, reason, sentence, ranking_step::text)
		FROM study_review_context ORDER BY id`
	const logQuery = `SELECT concat_ws('|', id::text, progress_id::text, material_id::text, grade, study_day::text)
		FROM study_review_log ORDER BY id`
	const discardQuery = `SELECT concat_ws('|', id::text, language, canonical_lemma, upos, discarded_at::text)
		FROM study_discard ORDER BY id`
	progressBefore := collect(t, progressQuery)
	materialBefore := collect(t, materialQuery)
	contextBefore := collect(t, contextQuery)
	logBefore := collect(t, logQuery)
	discardBefore := collect(t, discardQuery)

	migrateApplicationMigrationsToLatest(t, databaseURL)

	t.Run("the Fluency tables are dropped", func(t *testing.T) {
		for _, table := range []string{"study_fluency_response", "study_fluency_scan", "study_fluency_context"} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
			require.False(t, present, "%s is dropped", table)
		}
		var functions int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM pg_proc WHERE proname = 'study_fluency_response_append_only'`).Scan(&functions))
		assert.Zero(t, functions, "the append-only trigger function is dropped")
	})
	t.Run("the seed reference is dropped", func(t *testing.T) {
		var columns int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE table_name = 'study_review_context' AND column_name = 'seeded_from_fluency_context_id'`).Scan(&columns))
		assert.Zero(t, columns, "the seed column is dropped")
	})
	t.Run("Study progress survives", func(t *testing.T) {
		assert.Equal(t, progressBefore, collect(t, progressQuery))
	})
	t.Run("Study material survives", func(t *testing.T) {
		assert.Equal(t, materialBefore, collect(t, materialQuery))
	})
	t.Run("Review contexts survive", func(t *testing.T) {
		assert.Equal(t, contextBefore, collect(t, contextQuery))
	})
	t.Run("the review log survives", func(t *testing.T) {
		assert.Equal(t, logBefore, collect(t, logQuery))
	})
	t.Run("Discards survive", func(t *testing.T) {
		assert.Equal(t, discardBefore, collect(t, discardQuery))
	})
	t.Run("the down script restores the empty tables", func(t *testing.T) {
		down, err := migrations.FS.ReadFile("000139_drop_study_fluency.down.sql")
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(down))
		require.NoError(t, err)
		for _, table := range []string{"study_fluency_response", "study_fluency_scan", "study_fluency_context"} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
			require.True(t, present, "the down script restores %s", table)
			var rows int
			require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&rows))
			assert.Zero(t, rows, "%s is restored empty", table)
		}
	})
}

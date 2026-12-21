//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyBoostDropMigration pins spec #3274's retirement of Boosts: migration
// 131 drops both Boost tables, every other learner fact survives, and the down
// script restores the empty tables.
func TestStudyBoostDropMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresAt(t, ctx, 130)
	store := openIntegrationStore(t, ctx, databaseURL)
	defaultRetiredBookLanguageState(t, ctx, pool)
	owner, err := store.CreateUser(ctx, "boost-drop")
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Retained Book", MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageTag: "de",
	})
	require.NoError(t, err)

	var boostID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO study_boost(owner_id, language, book_id, created_at)
		VALUES($1, 'de', $2, now())
		RETURNING id`, owner.ID, book.ID).Scan(&boostID))
	_, err = pool.Exec(ctx, `
		INSERT INTO study_boost_item(owner_id, boost_id, rank, item_kind, language, canonical_lemma, upos)
		VALUES($1, $2, 1, 'word', 'de', 'haus', 'NOUN')`, owner.ID, boostID)
	require.NoError(t, err)

	// Study progress, Study material, Learned meanings and Discards survive.
	var materialID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO study_material(owner_id, language, canonical_lemma, upos, state, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation)
		VALUES($1, 'de', 'haus', 'NOUN', 'ready', $2, gen_random_uuid(), gen_random_uuid(), 0, 0, 'Das Haus.', 'Haus', 'house', 'The house.')
		RETURNING id`, owner.ID, book.ID).Scan(&materialID))
	_, err = pool.Exec(ctx, `
		INSERT INTO study_progress(owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, reps, scheduled_days)
		VALUES($1, 'de', 'haus', 'NOUN', $2, now(), 'house', 'learning', now() + interval '1 day', 2, 1)`, owner.ID, materialID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO study_discard(owner_id, language, canonical_lemma, upos, discarded_at)
		VALUES($1, 'de', 'weg', 'NOUN', now())`, owner.ID)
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
	progressBefore := collect(t, `SELECT p::text FROM study_progress p ORDER BY p.id`)
	// The columns are named rather than taken as `m::text`, so a later additive
	// column does not change what "survives" means.
	const materialQuery = `SELECT concat_ws('|', id::text, language, canonical_lemma, upos, state,
		COALESCE(book_id::text, ''), COALESCE(analysis_run_id::text, ''), COALESCE(corpus_id::text, ''),
		sentence_ordinal::text, token_ordinal::text, sentence, target_word, gloss, sentence_translation)
		FROM study_material ORDER BY id`
	materialBefore := collect(t, materialQuery)
	// The columns are named rather than taken as `d::text`, so a later additive
	// column does not change what "survives" means.
	const discardQuery = `SELECT concat_ws('|', id::text, owner_id::text, item_kind, language, canonical_lemma, upos, lexical_discriminator,
		COALESCE(progress_material_id::text, ''), COALESCE(progress_introduced_at::text, ''), discarded_at::text, recorded_at::text)
		FROM study_discard ORDER BY id`
	discardBefore := collect(t, discardQuery)

	migrateApplicationMigrationsToLatest(t, databaseURL)

	t.Run("the Boost tables are dropped", func(t *testing.T) {
		for _, table := range []string{"study_boost_item", "study_boost"} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
			require.False(t, present, "%s is dropped", table)
		}
	})
	t.Run("Study progress survives", func(t *testing.T) {
		assert.Equal(t, progressBefore, collect(t, `SELECT p::text FROM study_progress p ORDER BY p.id`))
	})
	t.Run("Study material survives", func(t *testing.T) {
		require.Equal(t, materialBefore, collect(t, materialQuery))
	})
	t.Run("the additive reading-evidence column leaves an existing row untouched", func(t *testing.T) {
		var fingerprintNull bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT reading_evidence_fingerprint IS NULL FROM study_material WHERE id=$1`, materialID).Scan(&fingerprintNull))
		require.True(t, fingerprintNull)
	})
	t.Run("Discards survive", func(t *testing.T) {
		assert.Equal(t, discardBefore, collect(t, discardQuery))
	})
	t.Run("the down script restores the empty tables", func(t *testing.T) {
		down, err := migrations.FS.ReadFile("000131_drop_study_boosts.down.sql")
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(down))
		require.NoError(t, err)
		for _, table := range []string{"study_boost_item", "study_boost"} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
			require.True(t, present, "the down script restores %s empty", table)
			var rows int
			require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&rows))
			assert.Zero(t, rows, "%s is restored empty", table)
		}
	})
}

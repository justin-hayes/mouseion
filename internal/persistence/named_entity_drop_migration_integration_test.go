//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// migrateApplicationBeforeNamedEntityDrop builds a database at the migration
// just before the named_entity drop.
func migrateApplicationBeforeNamedEntityDrop(databaseURL string) error {
	return migrateApplicationBefore(databaseURL, 115)
}

// TestNamedEntityDropMigrationRefusesToDiscardData pins the pre-migration
// check: the up script refuses to drop corpus_tokens.named_entity while any row
// holds a value, so a database that somehow wrote it is not silently discarded.
func TestNamedEntityDropMigrationRefusesToDiscardData(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, migrateApplicationBeforeNamedEntityDrop)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "named-entity-guard", false)
	require.NoError(t, err)
	_, _, runID, corpusID := insertMigrationAnalysisFixture(t, ctx, pool, store, owner.ID, "de", "named-entity-guard")
	_, err = pool.Exec(ctx, `
		INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset)
		VALUES($1,$2,$3,'unit',0,'Hallo',0,5)`, owner.ID, runID, corpusID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,
			surface,raw_lemma,canonical_lemma,upos,morphology,named_entity,start_offset,end_offset,dependency,head)
		VALUES($1,'de',$2,$3,0,0,'Hallo','Hallo','hallo','PROPN','{}','S-PER',0,5,'dep',0)`,
		owner.ID, runID, corpusID)
	require.NoError(t, err)

	err = migrateApplicationTo(databaseURL, 115)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refusing to drop it")
}

// TestNamedEntityColumnDropMigration pins ADR 0148 decision 2: the
// never-written corpus_tokens.named_entity column is gone at the latest schema,
// tokens still persist without it, and the down script restores a nullable
// column.
func TestNamedEntityColumnDropMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "named-entity-drop", false)
	require.NoError(t, err)

	t.Run("the column is gone", func(t *testing.T) {
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM information_schema.columns
				WHERE table_schema='public' AND table_name='corpus_tokens' AND column_name='named_entity'
			)`).Scan(&present))
		assert.False(t, present, "corpus_tokens.named_entity is dropped")
	})

	_, _, runID, corpusID := insertMigrationAnalysisFixture(t, ctx, pool, store, owner.ID, "de", "named-entity-drop")
	_, err = pool.Exec(ctx, `
		INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset)
		VALUES($1,$2,$3,'unit',0,'Hallo',0,5)`, owner.ID, runID, corpusID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,
			surface,raw_lemma,canonical_lemma,upos,morphology,start_offset,end_offset,dependency,head)
		VALUES($1,'de',$2,$3,0,0,'Hallo','Hallo','hallo','PROPN','{}',0,5,'dep',0)`,
		owner.ID, runID, corpusID)
	require.NoError(t, err)
	var surface string
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT surface FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 AND sentence_ordinal=0 AND token_ordinal=0`,
		owner.ID, runID, corpusID).Scan(&surface))
	assert.Equal(t, "Hallo", surface, "tokens persist without the dropped column")

	t.Run("the down script restores a nullable column", func(t *testing.T) {
		down, err := migrations.FS.ReadFile("000115_drop_named_entity.down.sql")
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(down))
		require.NoError(t, err)
		var nullable string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT is_nullable FROM information_schema.columns
			WHERE table_schema='public' AND table_name='corpus_tokens' AND column_name='named_entity'`).Scan(&nullable))
		assert.Equal(t, "YES", nullable)
	})
}

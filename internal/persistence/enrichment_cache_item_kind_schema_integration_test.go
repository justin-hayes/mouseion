//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEnrichmentCacheItemKindDefaultsToLemma proves the additive migration
// keeps every pre-kind row and insert a lemma, and constrains the kind. It
// reads the retained table directly because the table stays even though the
// enrichment store no longer implements the cache.
func TestEnrichmentCacheItemKindDefaultsToLemma(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, pool := testutil.Postgres(t, ctx, Migrate)

	insert := func(kind string) error {
		if kind == "" {
			_, err := pool.Exec(ctx, `
				INSERT INTO enrichment_cache(
					language, canonical_lemma, upos, provider, provider_version,
					sentence_hash, target_language, translation, fallback_gloss,
					sense_selection
				) VALUES ('de', 'kind-default', 'NOUN', 'migration-test', '1',
					'', 'en', 'translated', '', '[]')`)
			return err
		}
		_, err := pool.Exec(ctx, `
			INSERT INTO enrichment_cache(
				language, canonical_lemma, upos, item_kind, provider, provider_version,
				sentence_hash, target_language, translation, fallback_gloss,
				sense_selection
			) VALUES ('de', 'kind-default', 'NOUN', $1, 'migration-test', '1',
				'', 'en', 'translated', '', '[]')`, kind)
		return err
	}

	require.NoError(t, insert(""))

	var kind string
	require.NoError(t, pool.QueryRow(ctx, `SELECT item_kind FROM enrichment_cache WHERE canonical_lemma='kind-default'`).Scan(&kind))
	assert.Equal(t, "lemma", kind, "an insert without a kind is a lemma")

	require.NoError(t, insert("idiom"), "an idiom is a separate identity with the same text")
	require.Error(t, insert("phrase"), "the kind is constrained to lemma or idiom")
}

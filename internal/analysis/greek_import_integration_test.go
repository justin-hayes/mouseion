//go:build integration

package analysis

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestGreekImportWriterFailsWhenAnyCorpusWriteFails breaks one table at a time
// and expects the import to fail with no run published.
func TestGreekImportWriterFailsWhenAnyCorpusWriteFails(t *testing.T) {
	t.Parallel()
	for name, breakSQL := range map[string]string{
		"the artifact":         `ALTER TABLE normalized_corpus_artifacts RENAME TO normalized_corpus_artifacts_gone`,
		"the shared lemmas":    `ALTER TABLE shared_lemmas RENAME TO shared_lemmas_gone`,
		"the corpus":           `ALTER TABLE corpora RENAME TO corpora_gone`,
		"the corpus sentences": `ALTER TABLE corpus_sentences RENAME TO corpus_sentences_gone`,
		"the publication":      `ALTER TABLE book_current_analyses RENAME TO book_current_analyses_gone`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
			store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
			require.NoError(t, err)
			testutil.Cleanup(t, "store", store.Close)
			seed := seedGenerationBook(t, ctx, store, pool)
			_, err = pool.Exec(ctx, breakSQL)
			require.NoError(t, err)

			_, err = NewGreekImportWriter(store, fixedTriggerClock).WriteImportedAnalysis(ctx, ancientgreek.ImportWriteRequest{
				OwnerID: seed.ownerID, BookID: seed.bookID, Definition: seed.definition,
				SourceBytes: seed.data, FullText: seed.unit.FullText, UnitID: seed.unit.UnitID, UnitTitle: seed.definition.WorkTitle,
				Result: seed.unit.Result, SyntaxState: seed.unit.SyntaxState, NativeTagScheme: seed.unit.NativeTagScheme,
				AnalyzerName: seed.unit.AnalyzerName, AnalyzerVersion: seed.unit.AnalyzerVersion, ConfigIdentity: seed.unit.ConfigIdentity,
			})
			require.Error(t, err)

			var runs int
			require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM analysis_runs`).Scan(&runs))
			require.Zero(t, runs, "a failed import leaves no run")
		})
	}
}

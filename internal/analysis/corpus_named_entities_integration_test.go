//go:build integration

package analysis

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestAnalysisPersistsNamedEntitiesWithoutAddingVocabulary holds that a Named
// entity is stored as its own span row beside its words, and never as a token
// of its own (ADR 0148).
func TestAnalysisPersistsNamedEntitiesWithoutAddingVocabulary(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	url, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, url, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "analysis store", store.Close)
	owner, err := store.CreateUser(ctx, "entity-alice")
	require.NoError(t, err)
	const text = "Rosa besucht den Palazzo Madama."
	source, err := putAnalysisSource(ctx, store, owner.ID, "entity-source", "Rosa", text, "sha256:entity")
	require.NoError(t, err)
	unitID := domain.EPUBUnitID(0, "entity-source")
	at := func(start, end uint64) analyzer.SourceLocation {
		return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
	}
	word := func(surface, lemma string, upos domain.UPOS, start, end uint64) analyzer.Token {
		return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: "dep", Head: 1, Location: at(start, end)}
	}
	fake := &analyzertest.Fake{AnalyzeFunc: func(_ context.Context, req analyzer.AnalyzeRequest) (analyzer.Result, error) {
		return analyzer.Result{
			SchemaVersion: "1.2.0", Language: req.Language,
			Sentences: []analyzer.Sentence{{
				Text: text, Location: at(0, 31),
				Tokens: []analyzer.Token{
					{Surface: "Rosa", RawLemma: "Rosa", CanonicalLemma: "rosa", UPOS: "NOUN", Dependency: "root", Head: 0, Location: at(0, 4)},
					word("besucht", "besuchen", "VERB", 5, 12),
					word("den", "der", "DET", 13, 16),
					word("Palazzo", "Palazzo", "NOUN", 17, 24),
					word("Madama", "Madama", "NOUN", 25, 31),
				},
				Entities: []analyzer.NamedEntity{
					{FirstWord: 0, LastWord: 0, Type: analyzer.NamedEntityPerson},
					{FirstWord: 3, LastWord: 4, Type: analyzer.NamedEntityPlace},
				},
			}},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1", NamedEntityLabels: []string{"LOC", "PER"}},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "german-standard-post-1996", Version: "10"},
		}, nil
	}}
	client, err := NewClient(store.Pool(), store, fake, analyzertest.ReadyDepparseCapabilityProvider(), time.Now)
	require.NoError(t, err)
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "analysis client", client.Stop)
	service := NewService(store.Pool(), client)
	handle, err := service.SubmitAnalysis(ctx, owner.ID, source.ID)
	require.NoError(t, err)
	status, err := service.Wait(ctx, owner.ID, handle.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, status.State, "%+v", status)
	corpus, err := service.Result(ctx, owner.ID, handle.ID)
	require.NoError(t, err)

	t.Run("the spans are stored beside their words", func(t *testing.T) {
		rows, queryErr := pool.Query(ctx, `SELECT sentence_ordinal, first_word_ordinal, last_word_ordinal, type
			FROM corpus_named_entities WHERE owner_id=$1 AND corpus_id=$2 ORDER BY first_word_ordinal`, owner.ID, corpus.ID)
		require.NoError(t, queryErr)
		defer rows.Close()
		type stored struct {
			Sentence        int64
			First, Last     int64
			NamedEntityType string
		}
		var got []stored
		for rows.Next() {
			var row stored
			require.NoError(t, rows.Scan(&row.Sentence, &row.First, &row.Last, &row.NamedEntityType))
			got = append(got, row)
		}
		require.NoError(t, rows.Err())
		require.Equal(t, []stored{{0, 0, 0, "person"}, {0, 3, 4, "place"}}, got)
	})

	t.Run("the entity words add no tokens", func(t *testing.T) {
		var tokens int64
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM corpus_tokens WHERE owner_id=$1 AND corpus_id=$2`, owner.ID, corpus.ID).Scan(&tokens))
		require.Equal(t, int64(5), tokens, "the entity words are the tokens; the entity adds none")
	})

	t.Run("the run records the model's label set", func(t *testing.T) {
		var labels []string
		require.NoError(t, pool.QueryRow(ctx, `SELECT named_entity_labels FROM analysis_runs WHERE owner_id=$1 AND id=$2`, owner.ID, handle.RunID).Scan(&labels))
		require.Equal(t, []string{"LOC", "PER"}, labels)
	})
}

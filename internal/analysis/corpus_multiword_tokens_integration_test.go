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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAnalysisPersistsMultiwordTokensWithoutAddingVocabulary holds that a
// Multiword token is stored as its own row, beside its words, and never as a
// token of its own.
func TestAnalysisPersistsMultiwordTokensWithoutAddingVocabulary(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	url, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, url, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "analysis store", store.Close)
	owner, err := store.CreateUser(ctx, "mwt-alice")
	require.NoError(t, err)
	const text = "Er geht zum Haus."
	source, err := putAnalysisSource(ctx, store, owner.ID, "mwt-source", "Zum", text, "sha256:mwt")
	require.NoError(t, err)
	unitID := domain.EPUBUnitID(0, "mwt-source")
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
				Text: text, Location: at(0, 17),
				Tokens: []analyzer.Token{
					word("Er", "er", "PRON", 0, 2),
					{Surface: "geht", RawLemma: "gehen", CanonicalLemma: "gehen", UPOS: "VERB", Dependency: "root", Head: 1, Location: at(3, 7)},
					word("zu", "zu", "ADP", 8, 11), word("dem", "der", "DET", 8, 11), word("Haus", "haus", "NOUN", 12, 16),
				},
				MultiwordTokens: []analyzer.MultiwordToken{{FirstWord: 2, LastWord: 3, WrittenForm: "zum", Location: at(8, 11)}},
			}},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "german-standard-post-1996", Version: "8"},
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

	var first, last, start, end int64
	var written string
	require.NoError(t, pool.QueryRow(ctx, `SELECT first_word_ordinal,last_word_ordinal,written_form,start_offset,end_offset FROM corpus_multiword_tokens WHERE owner_id=$1 AND corpus_id=$2`, owner.ID, corpus.ID).Scan(&first, &last, &written, &start, &end))
	assert.Equal(t, []any{int64(2), int64(3), "zum", int64(8), int64(11)}, []any{first, last, written, start, end})

	var tokens int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM corpus_tokens WHERE owner_id=$1 AND corpus_id=$2`, owner.ID, corpus.ID).Scan(&tokens))
	assert.Equal(t, int64(5), tokens, "the words are the tokens; the written form adds none")
	var zum int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM corpus_tokens WHERE owner_id=$1 AND corpus_id=$2 AND surface='zum'`, owner.ID, corpus.ID).Scan(&zum))
	assert.Zero(t, zum)
}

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
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAnalysisPersistsNativeTagsAndTheRunScheme holds that the producer's
// language-specific tag is stored beside each word and that the run records the
// tagset the capability provider names, while adding no vocabulary.
func TestAnalysisPersistsNativeTagsAndTheRunScheme(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	url, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, url)
	require.NoError(t, err)
	testutil.Cleanup(t, "analysis store", store.Close)
	owner, err := store.CreateUser(ctx, "native-tag-alice", false)
	require.NoError(t, err)
	const text = "Der Hund schläft."
	source, err := putAnalysisSource(ctx, store, owner.ID, "native-source", "Native", text, "sha256:native")
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: "Native", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	require.NoError(t, store.LinkSourceToBook(ctx, owner.ID, book.ID, source.ID))
	require.NoError(t, store.SetBookDisposition(ctx, owner.ID, book.ID, domain.BookDispositionToRead))

	unitID := domain.EPUBUnitID(0, "native-source")
	at := func(start, end uint64) analyzer.SourceLocation {
		return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
	}
	word := func(surface, lemma, upos, nativeTag string, start, end uint64) analyzer.Token {
		return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: "dep", Head: 1, NativeTag: nativeTag, Location: at(start, end)}
	}
	fake := &analyzertest.Fake{AnalyzeFunc: func(_ context.Context, req analyzer.AnalyzeRequest) (analyzer.Result, error) {
		return analyzer.Result{
			SchemaVersion: "1.2.0", Language: req.Language, NativeTagScheme: "stts",
			Sentences: []analyzer.Sentence{{
				Text: text, Location: at(0, 17),
				Tokens: []analyzer.Token{
					word("Der", "der", "DET", "ART", 0, 3),
					word("Hund", "hund", "NOUN", "NN", 4, 8),
					{Surface: "schläft", RawLemma: "schlafen", CanonicalLemma: "schlafen", UPOS: "VERB", Dependency: "root", Head: 2, NativeTag: "VVFIN", Location: at(9, 16)},
					word(".", ".", "PUNCT", "", 16, 17),
				},
			}},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "german-standard-post-1996", Version: "9"},
		}, nil
	}}
	provider := analyzertest.CapabilityProvider{Value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{{
		Language: "de", SupportedFeatures: []string{analyzer.FeatureDepparse}, Ready: true, NativeTagScheme: "stts",
	}}}}
	client, err := NewClient(store.Pool(), fake, provider)
	require.NoError(t, err)
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "analysis client", client.Stop)
	service := NewService(store.Pool(), client)
	handle, err := service.SubmitToReadBookAnalysis(ctx, owner.ID, book.ID, source.ID)
	require.NoError(t, err)
	status, err := service.Wait(ctx, owner.ID, handle.ID)
	require.NoError(t, err)
	require.Equal(t, rivertype.JobStateCompleted, status.State, "%+v", status)

	t.Run("the run records the tagset the corpus declared", func(t *testing.T) {
		var scheme string
		require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(native_tag_scheme, '') FROM analysis_runs WHERE owner_id=$1 AND id=$2`, owner.ID, handle.RunID).Scan(&scheme))
		require.Equal(t, "stts", scheme, "the run records the tagset the analyzed corpus declared")
	})

	t.Run("each word stores its Native tag, and NULL for none", func(t *testing.T) {
		rows, err := pool.Query(ctx, `SELECT surface, COALESCE(native_tag, '') FROM corpus_tokens WHERE owner_id=$1 AND analysis_run_id=$2 ORDER BY token_ordinal`, owner.ID, handle.RunID)
		require.NoError(t, err)
		defer rows.Close()
		var got []string
		for rows.Next() {
			var surface, nativeTag string
			require.NoError(t, rows.Scan(&surface, &nativeTag))
			got = append(got, surface+"="+nativeTag)
		}
		require.NoError(t, rows.Err())
		require.Equal(t, []string{"Der=ART", "Hund=NN", "schläft=VVFIN", ".="}, got, "an empty Native tag stores NULL, read back as empty")
	})

	t.Run("Native tags add no vocabulary", func(t *testing.T) {
		require.Eventually(t, func() bool {
			rows, err := pool.Query(ctx, `SELECT canonical_lemma || '=' || occurrence_count FROM vocabulary_browse_counts WHERE owner_id=$1 AND book_id=$2 ORDER BY canonical_lemma`, owner.ID, book.ID)
			if err != nil {
				return false
			}
			defer rows.Close()
			var counts []string
			for rows.Next() {
				var count string
				if err := rows.Scan(&count); err != nil {
					return false
				}
				counts = append(counts, count)
			}
			return rows.Err() == nil && assert.ObjectsAreEqual([]string{"hund=1", "schlafen=1"}, counts)
		}, 10*time.Second, 25*time.Millisecond, "Native tags add no vocabulary")
	})
}

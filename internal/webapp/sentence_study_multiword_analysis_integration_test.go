//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAnalyzedMultiwordTokenShowsOnceInSentenceStudy runs a fake analyzer's
// "Er geht zum Haus." (zum expanded to zu + dem) through analysis persistence,
// then requests Sentence study over HTTP.
func TestAnalyzedMultiwordTokenShowsOnceInSentenceStudy(t *testing.T) {
	t.Setenv("MOUSEION_SECRET", "multiword-analysis-secret-0123456789")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	learner := createAccount(t, ctx, store, "multiword-alice", "alice-password")

	const text = "Er geht zum Haus."
	unitID := domain.EPUBUnitID(0, "multiword-source")
	book, err := store.CreateBook(ctx, domain.Book{OwnerID: learner.ID, Title: "Zum", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	source, err := store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: learner.ID, Language: "de", SourceIdentifier: "multiword-source", Title: "Zum",
		MediaType: "application/epub+zip", ContentHash: "sha256:multiword", Content: []byte(text), FullText: text,
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: unitID, Order: 0, SpineIndex: 0, ManifestID: "multiword-source", SourceHref: "multiword-source", ResolvedHref: "multiword-source",
		Text: text, EndOffset: uint64(len([]rune(text))), MediaType: "application/xhtml+xml", Linear: true,
	}}})
	require.NoError(t, err)
	require.NoError(t, store.LinkSourceToBook(ctx, learner.ID, book.ID, source.ID))
	require.NoError(t, store.SetBookDisposition(ctx, learner.ID, book.ID, domain.BookDispositionToRead))

	at := func(start, end uint64) analyzer.SourceLocation {
		return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
	}
	word := func(surface, lemma, upos, dependency string, head uint32, morphology map[string]string, start, end uint64) analyzer.Token {
		return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: head, Morphology: morphology, Location: at(start, end)}
	}
	fake := &analyzertest.Fake{AnalyzeFunc: func(_ context.Context, req analyzer.AnalyzeRequest) (analyzer.Result, error) {
		sentence := analyzer.Sentence{Text: text, Location: at(0, 17), Tokens: []analyzer.Token{
			word("Er", "er", "PRON", "nsubj", 1, nil, 0, 2),
			word("geht", "gehen", "VERB", "root", 1, nil, 3, 7),
			word("zu", "zu", "ADP", "case", 4, nil, 8, 11),
			word("dem", "der", "DET", "det", 4, map[string]string{"Case": "Dat", "Gender": "Neut", "Number": "Sing"}, 8, 11),
			word("Haus", "haus", "NOUN", "obl", 1, nil, 12, 16),
		}}
		sentence.MultiwordTokens = []analyzer.MultiwordToken{{FirstWord: 2, LastWord: 3, WrittenForm: "zum", Location: at(8, 11)}}
		return analyzer.Result{SchemaVersion: "1.2.0", Language: req.Language, Sentences: []analyzer.Sentence{sentence},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "german-standard-post-1996", Version: "8"}}, nil
	}}
	client, err := analysis.NewClient(pool, fake, analyzertest.ReadyDepparseCapabilityProvider())
	require.NoError(t, err)
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "analysis client", client.Stop)
	service := analysis.NewService(pool, client)
	handle, err := service.SubmitToReadBookAnalysis(ctx, learner.ID, book.ID, source.ID)
	require.NoError(t, err)
	status, err := service.Wait(ctx, learner.ID, handle.ID)
	require.NoError(t, err)
	require.Equal(t, rivertype.JobStateCompleted, status.State, status.Error)

	authService := auth.New(store, time.Hour)
	h := New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: storeDependencies(store), CatalogueSync: fixtures.NewCatalogueSync(fixtures.NewStore()), Analysis: fixtures.Analysis{}, SessionLifetime: time.Hour})
	cookies, _ := loginCookies(t, h, learner.Username, "alice-password")
	require.NoError(t, store.SetActiveStudyLanguage(ctx, learner.ID, "de"))

	var runID, corpusID string
	require.NoError(t, pool.QueryRow(ctx, `SELECT analysis_run_id::text, corpus_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, learner.ID, book.ID).Scan(&runID, &corpusID))
	query := url.Values{"book": {book.ID}, "run": {runID}, "corpus": {corpusID}, "unit": {unitID}, "sentence": {"0"}, "target": {"1"}}
	response := getAs(t, h, "/de/corpus/concordance/sentence?"+query.Encode(), cookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	body := response.Body.String()
	_, after, _ := strings.Cut(body, `<p class="sentence-study-line">`)
	line, _, _ := strings.Cut(after, "</p>")

	assert.Equal(t, 1, strings.Count(line, ">zum<"), "zum is shown once")
	assert.Contains(t, line, ">zu<")
	assert.Contains(t, line, ">dem<")
	assert.Contains(t, line, "SG.N.DAT", "dem keeps its own morphology")
	assert.NotContains(t, body, "could not be aligned safely", "no word of zum degrades")

	t.Run("Book vocabulary counts do not include the written form", func(t *testing.T) {
		var tokens, zum int64
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE surface='zum' OR canonical_lemma='zum') FROM corpus_tokens WHERE analysis_run_id=$1`, runID).Scan(&tokens, &zum))
		assert.Equal(t, int64(5), tokens)
		assert.Zero(t, zum)
		rows, err := pool.Query(ctx, `SELECT canonical_lemma FROM vocabulary_browse_counts WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 ORDER BY canonical_lemma`, learner.ID, book.ID, runID)
		require.NoError(t, err)
		defer rows.Close()
		var lemmas []string
		for rows.Next() {
			var lemma string
			require.NoError(t, rows.Scan(&lemma))
			lemmas = append(lemmas, lemma)
		}
		require.NoError(t, rows.Err())
		assert.Equal(t, []string{"gehen", "haus"}, lemmas, "the same content-word counts as without the Multiword token")
	})
}

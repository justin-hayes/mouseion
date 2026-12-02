//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/require"
)

const nativeTagText = "Der Hund schläft."

// nativeTagBook is a Book analysed through the analysis pipeline from
// nativeTagText, with the given Native tag scheme reported by the capability
// provider.
type nativeTagBook struct {
	book     domain.Book
	runID    string
	corpusID string
	unitID   string
}

// analyzeNativeTagBook runs a fake analyzer's "Der Hund schläft." through
// analysis persistence. Every word carries an STTS tag; scheme is the tagset
// the analyzed corpus declares. The capability provider always reports stts,
// so a corpus that declares no scheme also proves the run's scheme comes from
// the corpus it analysed, not the service's current capabilities.
func analyzeNativeTagBook(t *testing.T, s *lookupsSetup, suffix, scheme string) nativeTagBook {
	t.Helper()
	ctx := t.Context()
	unitID := domain.EPUBUnitID(0, suffix)
	book, err := s.store.CreateBook(ctx, domain.Book{OwnerID: s.alice.ID, Title: "Native " + suffix, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	source, err := s.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: s.alice.ID, Language: "de", SourceIdentifier: suffix, Title: "Native " + suffix,
		MediaType: "application/epub+zip", ContentHash: "sha256:" + suffix, Content: []byte(nativeTagText), FullText: nativeTagText,
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: unitID, Order: 0, SpineIndex: 0, ManifestID: suffix, SourceHref: suffix, ResolvedHref: suffix,
		Text: nativeTagText, EndOffset: uint64(len([]rune(nativeTagText))), MediaType: "application/xhtml+xml", Linear: true,
	}}})
	require.NoError(t, err)
	require.NoError(t, s.store.LinkSourceToBook(ctx, s.alice.ID, book.ID, source.ID))
	require.NoError(t, s.store.SetBookDisposition(ctx, s.alice.ID, book.ID, domain.BookDispositionToRead))

	at := func(start, end uint64) analyzer.SourceLocation {
		return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
	}
	word := func(surface, lemma, upos, nativeTag, dependency string, head uint32, start, end uint64) analyzer.Token {
		return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: head, NativeTag: nativeTag, Location: at(start, end)}
	}
	fake := &analyzertest.Fake{AnalyzeFunc: func(_ context.Context, req analyzer.AnalyzeRequest) (analyzer.Result, error) {
		return analyzer.Result{SchemaVersion: "1.2.0", Language: req.Language, NativeTagScheme: scheme, Sentences: []analyzer.Sentence{{
			Text: nativeTagText, Location: at(0, uint64(len([]rune(nativeTagText)))),
			Tokens: []analyzer.Token{
				word("Der", "der", "DET", "ART", "det", 1, 0, 3),
				word("Hund", "hund", "NOUN", "NN", "nsubj", 2, 4, 8),
				word("schläft", "schlafen", "VERB", "VVFIN", "root", 2, 9, 16),
				word(".", ".", "PUNCT", "", "punct", 2, 16, 17),
			},
		}},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "german-standard-post-1996", Version: "9"}}, nil
	}}
	provider := analyzertest.CapabilityProvider{Value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{{
		Language: "de", SupportedFeatures: []string{analyzer.FeatureDepparse}, Ready: true, NativeTagScheme: "stts",
	}}}}
	pool := s.store.Pool()
	client, err := analysis.NewClient(pool, fake, provider)
	require.NoError(t, err)
	require.NoError(t, client.Start(ctx))
	service := analysis.NewService(pool, client)
	handle, err := service.SubmitToReadBookAnalysis(ctx, s.alice.ID, book.ID, source.ID)
	require.NoError(t, err)
	status, err := service.Wait(ctx, s.alice.ID, handle.ID)
	// Stop this Book's client before returning: a client left running would
	// also work the next Book's jobs with this Book's fake analyzer.
	require.NoError(t, client.Stop(ctx))
	require.NoError(t, err)
	require.Equal(t, rivertype.JobStateCompleted, status.State, status.Error)

	fixture := nativeTagBook{book: book, runID: handle.RunID, unitID: unitID}
	require.NoError(t, pool.QueryRow(ctx, `SELECT corpus_id::text FROM analysis_runs WHERE owner_id=$1 AND id=$2`, s.alice.ID, handle.RunID).Scan(&fixture.corpusID))
	require.NoError(t, s.store.SetActiveStudyLanguage(ctx, s.alice.ID, "de"))
	return fixture
}

// TestAnalyzedNativeTagShowsInSentenceStudy runs a tagged German analysis
// through persistence and requests Sentence study over HTTP: a corpus that
// declares a tagset shows the tag and its name beside UPOS, and a corpus with
// no scheme shows neither even though the capability provider reports one.
func TestAnalyzedNativeTagShowsInSentenceStudy(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)

	schemed := analyzeNativeTagBook(t, s, "native-stts", "stts")
	unschemed := analyzeNativeTagBook(t, s, "native-none", "")

	t.Run("shows the tag and its tagset name beside UPOS", func(t *testing.T) {
		body := sentenceStudyBody(t, s, schemed)
		require.Contains(t, body, `<code>NOUN</code><span class="metadata"> · NN (STTS)</span>`, "the tag and its tagset name sit beside UPOS")
		require.Contains(t, body, `<code>DET</code><span class="metadata"> · ART (STTS)</span>`)
	})

	t.Run("records the scheme the analyzed corpus declared", func(t *testing.T) {
		var scheme string
		require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT COALESCE(native_tag_scheme, '') FROM analysis_runs WHERE owner_id=$1 AND id=$2`, s.alice.ID, schemed.runID).Scan(&scheme))
		require.Equal(t, "stts", scheme)
	})

	t.Run("shows neither for a corpus with no scheme, even when capabilities report one", func(t *testing.T) {
		body := sentenceStudyBody(t, s, unschemed)
		require.NotContains(t, body, "(STTS)", "a run without a scheme shows no Native tag")
		require.NotContains(t, body, `<span class="metadata"> · `, "a run without a scheme adds no metadata span")
		var scheme string
		require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT COALESCE(native_tag_scheme, '') FROM analysis_runs WHERE owner_id=$1 AND id=$2`, s.alice.ID, unschemed.runID).Scan(&scheme))
		require.Empty(t, scheme, "a corpus that declares no scheme records none")
	})

	t.Run("Book vocabulary counts do not change", func(t *testing.T) {
		tokens, lemmas := analyzeCounts(t, s, schemed)
		require.Equal(t, int64(4), tokens)
		require.Equal(t, []string{"hund=1", "schlafen=1"}, lemmas)
		untaggedTokens, untaggedLemmas := analyzeCounts(t, s, unschemed)
		require.Equal(t, tokens, untaggedTokens, "a Native tag adds no token")
		require.Equal(t, lemmas, untaggedLemmas, "a Native tag adds no vocabulary")
	})
}

func sentenceStudyBody(t *testing.T, s *lookupsSetup, fixture nativeTagBook) string {
	t.Helper()
	query := url.Values{"book": {fixture.book.ID}, "run": {fixture.runID}, "corpus": {fixture.corpusID}, "unit": {fixture.unitID}, "sentence": {"0"}, "target": {"1"}}
	response := getAs(t, s.h, "/de/corpus/concordance/sentence?"+query.Encode(), s.aliceCookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	return response.Body.String()
}

// analyzeCounts reads the analysed token count and the Book's vocabulary
// projection as sorted lemma=count strings, waiting for the projection to
// publish.
func analyzeCounts(t *testing.T, s *lookupsSetup, fixture nativeTagBook) (int64, []string) {
	t.Helper()
	ctx := t.Context()
	pool := s.store.Pool()
	var tokens int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM corpus_tokens WHERE owner_id=$1 AND analysis_run_id=$2`, s.alice.ID, fixture.runID).Scan(&tokens))
	var lemmas []string
	require.Eventually(t, func() bool {
		rows, err := pool.Query(ctx, `SELECT canonical_lemma || '=' || occurrence_count FROM vocabulary_browse_counts WHERE owner_id=$1 AND book_id=$2 ORDER BY canonical_lemma`, s.alice.ID, fixture.book.ID)
		if err != nil {
			return false
		}
		defer rows.Close()
		lemmas = lemmas[:0]
		for rows.Next() {
			var lemma string
			if err := rows.Scan(&lemma); err != nil {
				return false
			}
			lemmas = append(lemmas, lemma)
		}
		return rows.Err() == nil && len(lemmas) > 0
	}, 10*time.Second, 25*time.Millisecond, "the Book vocabulary projection publishes")
	return tokens, lemmas
}

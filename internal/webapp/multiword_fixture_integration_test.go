//go:build integration

package webapp

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/require"
)

const zumText = "Er geht zum Haus."

// zumBook is a Book analysed through the analysis pipeline from zumText.
type zumBook struct {
	book     domain.Book
	source   domain.SourceMaterial
	runID    string
	corpusID string
	unitID   string
}

// analyzeZumBook runs a fake analyzer's "Er geht zum Haus." through analysis
// persistence for alice and returns the analysed Book. With multiword, zum is
// expanded to zu + dem (sharing its span, as Stanza reports them) under one
// Multiword token; without it, zum is one word.
func analyzeZumBook(t *testing.T, s *lookupsSetup, suffix string, multiword bool) zumBook {
	t.Helper()
	ctx := t.Context()
	unitID := domain.EPUBUnitID(0, suffix)
	book, err := s.store.CreateBook(ctx, domain.Book{OwnerID: s.alice.ID, Title: "Zum " + suffix, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	source, err := s.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: s.alice.ID, Language: "de", SourceIdentifier: suffix, Title: "Zum " + suffix,
		MediaType: "application/epub+zip", ContentHash: "sha256:" + suffix, Content: []byte(zumText), FullText: zumText,
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: unitID, Order: 0, SpineIndex: 0, ManifestID: suffix, SourceHref: suffix, ResolvedHref: suffix,
		Text: zumText, EndOffset: uint64(len([]rune(zumText))), MediaType: "application/xhtml+xml", Linear: true,
	}}})
	require.NoError(t, err)
	require.NoError(t, s.store.LinkSourceToBook(ctx, s.alice.ID, book.ID, source.ID))
	require.NoError(t, s.store.SetBookDisposition(ctx, s.alice.ID, book.ID, domain.BookDispositionToRead))

	at := func(start, end uint64) analyzer.SourceLocation {
		return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
	}
	word := func(surface, lemma, upos, dependency string, head uint32, morphology map[string]string, start, end uint64) analyzer.Token {
		return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: head, Morphology: morphology, Location: at(start, end)}
	}
	fake := &analyzertest.Fake{AnalyzeFunc: func(_ context.Context, req analyzer.AnalyzeRequest) (analyzer.Result, error) {
		sentence := analyzer.Sentence{Text: zumText, Location: at(0, 17)}
		if multiword {
			sentence.Tokens = []analyzer.Token{
				word("Er", "er", "PRON", "nsubj", 1, nil, 0, 2),
				word("geht", "gehen", "VERB", "root", 1, nil, 3, 7),
				word("zu", "zu", "ADP", "case", 4, nil, 8, 11),
				word("dem", "der", "DET", "det", 4, map[string]string{"Case": "Dat", "Gender": "Neut", "Number": "Sing"}, 8, 11),
				word("Haus", "haus", "NOUN", "obl", 1, nil, 12, 16),
			}
			sentence.MultiwordTokens = []analyzer.MultiwordToken{{FirstWord: 2, LastWord: 3, WrittenForm: "zum", Location: at(8, 11)}}
		} else {
			sentence.Tokens = []analyzer.Token{
				word("Er", "er", "PRON", "nsubj", 1, nil, 0, 2),
				word("geht", "gehen", "VERB", "root", 1, nil, 3, 7),
				word("zum", "zum", "NOUN", "obl", 1, nil, 8, 11),
				word("Haus", "haus", "NOUN", "obl", 1, nil, 12, 16),
			}
		}
		return analyzer.Result{SchemaVersion: "1.2.0", Language: req.Language, Sentences: []analyzer.Sentence{sentence},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "german-standard-post-1996", Version: "8"}}, nil
	}}
	pool := s.store.Pool()
	client, err := analysis.NewClient(pool, fake, analyzertest.ReadyDepparseCapabilityProvider())
	require.NoError(t, err)
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "analysis client", client.Stop)
	service := analysis.NewService(pool, client)
	handle, err := service.SubmitToReadBookAnalysis(ctx, s.alice.ID, book.ID, source.ID)
	require.NoError(t, err)
	status, err := service.Wait(ctx, s.alice.ID, handle.ID)
	require.NoError(t, err)
	require.Equal(t, rivertype.JobStateCompleted, status.State, status.Error)

	fixture := zumBook{book: book, source: source, unitID: unitID}
	require.NoError(t, pool.QueryRow(ctx, `SELECT analysis_run_id::text, corpus_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, s.alice.ID, book.ID).Scan(&fixture.runID, &fixture.corpusID))
	require.NoError(t, s.store.SetActiveStudyLanguage(ctx, s.alice.ID, "de"))
	return fixture
}

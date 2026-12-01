//go:build integration

package webapp

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/require"
)

// multiwordExportHandler serves the web application with the store behind the
// CoNLL-U download.
func multiwordExportHandler(store *persistence.PostgresStore) http.Handler {
	authService := auth.New(store, time.Hour)
	deps := storeDependencies(store)
	deps.AnalysisExport = store
	return New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: deps, SessionLifetime: time.Hour})
}

// downloadExport requests the Book's CoNLL-U export and parses it.
func downloadExport(t *testing.T, h http.Handler, bookID string, cookies []*http.Cookie) testutil.CoNLLUDocument {
	t.Helper()
	response := getAs(t, h, "/books/"+bookID+"/analysis.conllu", cookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	return testutil.ParseCoNLLU(t, response.Body.String())
}

// conlluLineIDs lists the token-line IDs of a sentence in file order.
func conlluLineIDs(lines []testutil.CoNLLULine) []string {
	ids := make([]string, len(lines))
	for index, line := range lines {
		ids[index] = line.ID
	}
	return ids
}

const dirglieloText = "Voglio dirglielo."

// analyzeDirglieloBook runs a fake analyzer's "Voglio dirglielo." through
// analysis persistence for alice and returns the analysed Book. dirglielo is
// expanded to dir + glie + lo under one Multiword token over three words.
func analyzeDirglieloBook(t *testing.T, s *lookupsSetup, suffix string) domain.Book {
	t.Helper()
	ctx := t.Context()
	unitID := domain.EPUBUnitID(0, suffix)
	book, err := s.store.CreateBook(ctx, domain.Book{OwnerID: s.alice.ID, Title: "Dirglielo " + suffix, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "it"})
	require.NoError(t, err)
	source, err := s.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: s.alice.ID, Language: "it", SourceIdentifier: suffix, Title: "Dirglielo " + suffix,
		MediaType: "application/epub+zip", ContentHash: "sha256:" + suffix, Content: []byte(dirglieloText), FullText: dirglieloText,
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: unitID, Order: 0, SpineIndex: 0, ManifestID: suffix, SourceHref: suffix, ResolvedHref: suffix,
		Text: dirglieloText, EndOffset: uint64(len([]rune(dirglieloText))), MediaType: "application/xhtml+xml", Linear: true,
	}}})
	require.NoError(t, err)
	require.NoError(t, s.store.LinkSourceToBook(ctx, s.alice.ID, book.ID, source.ID))
	require.NoError(t, s.store.SetBookDisposition(ctx, s.alice.ID, book.ID, domain.BookDispositionToRead))

	at := func(start, end uint64) analyzer.SourceLocation {
		return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
	}
	word := func(surface, lemma, upos, dependency string, head uint32, start, end uint64) analyzer.Token {
		return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: head, Location: at(start, end)}
	}
	fake := &analyzertest.Fake{AnalyzeFunc: func(_ context.Context, req analyzer.AnalyzeRequest) (analyzer.Result, error) {
		sentence := analyzer.Sentence{Text: dirglieloText, Location: at(0, uint64(len([]rune(dirglieloText))))}
		sentence.Tokens = []analyzer.Token{
			word("Voglio", "volere", "VERB", "root", 0, 0, 6),
			// Every word of the token keeps its span, so with no range line each
			// would carry the marker of the punctuation that follows.
			word("dir", "dire", "VERB", "ccomp", 0, 7, 16),
			word("glie", "gli", "PRON", "iobj", 0, 7, 16),
			word("lo", "lo", "PRON", "obj", 0, 7, 16),
			word(".", ".", "PUNCT", "punct", 0, 16, 17),
		}
		sentence.MultiwordTokens = []analyzer.MultiwordToken{{FirstWord: 1, LastWord: 3, WrittenForm: "dirglielo", Location: at(7, 16)}}
		return analyzer.Result{SchemaVersion: "1.2.0", Language: req.Language, Sentences: []analyzer.Sentence{sentence},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "italian-standard", Version: "1"}}, nil
	}}
	pool := s.store.Pool()
	client, err := analysis.NewClient(pool, fake, analyzertest.ReadyDepparseCapabilityProvider())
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
	require.NoError(t, s.store.SetActiveStudyLanguage(ctx, s.alice.ID, "it"))
	return book
}

func TestAnalysisExportWritesGermanMultiwordTokenRangeLine(t *testing.T) {
	s := newLookupsSetup(t)
	fixture := analyzeZumBook(t, s, "export-zum", zumMultiword)
	h := multiwordExportHandler(s.store)
	cookies, _ := loginCookies(t, h, s.alice.Username, "alice-password")

	document := downloadExport(t, h, fixture.book.ID, cookies)
	require.Len(t, document.Sentences, 1)
	lines := document.Sentences[0].Lines
	require.Equal(t, []string{"1", "2", "3-4", "3", "4", "5"}, conlluLineIDs(lines))
	rangeLine := lines[2]
	require.Equal(t, testutil.CoNLLURange, rangeLine.Kind)
	require.Equal(t, "zum", rangeLine.Form, "the range line carries the written form")
	require.Equal(t, []string{"zu", "dem"}, []string{lines[3].Form, lines[4].Form}, "the words follow the range line")
}

func TestAnalysisExportWritesItalianMultiwordTokenOverThreeWords(t *testing.T) {
	s := newLookupsSetup(t)
	book := analyzeDirglieloBook(t, s, "export-dirglielo")
	h := multiwordExportHandler(s.store)
	cookies, _ := loginCookies(t, h, s.alice.Username, "alice-password")

	lines := downloadExport(t, h, book.ID, cookies).Sentences[0].Lines
	require.Equal(t, []string{"1", "2-4", "2", "3", "4", "5"}, conlluLineIDs(lines))
	rangeLine := lines[1]
	require.Equal(t, testutil.CoNLLURange, rangeLine.Kind)
	require.Equal(t, "dirglielo", rangeLine.Form, "one range line covers the three words")
	require.Equal(t, "No", rangeLine.Misc["SpaceAfter"], "SpaceAfter=No sits on the range line")
	sentence := testutil.CoNLLUSentence{Lines: lines}
	for _, word := range sentence.Words() {
		_, marked := word.Misc["SpaceAfter"]
		require.False(t, marked, "word %s of the range carries no SpaceAfter", word.ID)
	}
}

func TestAnalysisExportWithoutMultiwordTokensWritesNoRangeLine(t *testing.T) {
	s := newLookupsSetup(t)
	fixture := analyzeZumBook(t, s, "export-one-word", zumOneWord)
	h := multiwordExportHandler(s.store)
	cookies, _ := loginCookies(t, h, s.alice.Username, "alice-password")

	document := downloadExport(t, h, fixture.book.ID, cookies)
	require.Len(t, document.Sentences, 1)
	lines := document.Sentences[0].Lines
	require.Equal(t, []string{"1", "2", "3", "4"}, conlluLineIDs(lines))
	for _, line := range lines {
		require.NotEqual(t, testutil.CoNLLURange, line.Kind, "an older analysis has no Multiword tokens, so line %s is a word", line.ID)
	}
}

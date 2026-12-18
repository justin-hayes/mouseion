//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/require"
)

// analysisExportHandler serves the web application with the store behind the
// CoNLL-U download.
func analysisExportHandler(store *persistence.PostgresStore) http.Handler {
	authService := auth.New(store, time.Hour, time.Now)
	deps := storeDependencies(store)
	deps.AnalysisExport = store
	return New(Services{Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: deps, SessionLifetime: time.Hour})
}

// downloadExport requests the Book's CoNLL-U export and parses it.
func downloadExport(t *testing.T, h http.Handler, bookID string, cookies []*http.Cookie) testutil.CoNLLUDocument {
	t.Helper()
	response := getAs(t, h, "/books/"+bookID+"/analysis.conllu", cookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	return testutil.ParseCoNLLU(t, response.Body.String())
}

// analysisExportRequester downloads a Book's CoNLL-U export as one
// authenticated learner of a Lookups setup.
type analysisExportRequester struct {
	t       *testing.T
	h       http.Handler
	cookies []*http.Cookie
}

// newAnalysisExportRequester serves the export for the setup's learner and
// signs in as them.
func newAnalysisExportRequester(t *testing.T, s *lookupsSetup) *analysisExportRequester {
	t.Helper()
	h := analysisExportHandler(s.store)
	cookies, _ := loginCookies(t, h, s.alice.Username, "alice-password")
	return &analysisExportRequester{t: t, h: h, cookies: cookies}
}

// download requests the Book's export and parses it.
func (r *analysisExportRequester) download(bookID string) testutil.CoNLLUDocument {
	r.t.Helper()
	return downloadExport(r.t, r.h, bookID, r.cookies)
}

const dirglieloText = "Voglio dirglielo."

// analyzeDirglieloBook runs a fake analyzer's "Voglio dirglielo." through
// analysis persistence for alice and returns the analysed Book. dirglielo is
// expanded to dir + glie + lo under one Multiword token over three words.
func analyzeDirglieloBook(t *testing.T, s *lookupsSetup, suffix string) analyzedBook {
	t.Helper()
	fixture := analyzeBook(t, s, suffix, "it", "Dirglielo "+suffix, dirglieloText, func(unitID string, _ analyzer.AnalyzeRequest) analyzer.Result {
		at := func(start, end uint64) analyzer.SourceLocation {
			return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
		}
		word := func(surface, lemma string, upos domain.UPOS, dependency string, start, end uint64) analyzer.Token {
			return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: 0, Location: at(start, end)}
		}
		sentence := analyzer.Sentence{Text: dirglieloText, Location: at(0, uint64(len([]rune(dirglieloText))))}
		sentence.Tokens = []analyzer.Token{
			word("Voglio", "volere", "VERB", "root", 0, 6),
			// Every word of the token keeps its span, so with no range line each
			// would carry the marker of the punctuation that follows.
			word("dir", "dire", "VERB", "ccomp", 7, 16),
			word("glie", "gli", "PRON", "iobj", 7, 16),
			word("lo", "lo", "PRON", "obj", 7, 16),
			word(".", ".", "PUNCT", "punct", 16, 17),
		}
		sentence.MultiwordTokens = []analyzer.MultiwordToken{{FirstWord: 1, LastWord: 3, WrittenForm: "dirglielo", Location: at(7, 16)}}
		return analyzer.Result{
			SchemaVersion: "1.2.0", Language: "it", Sentences: []analyzer.Sentence{sentence},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "italian-standard", Version: "1"},
		}
	})
	require.NoError(t, s.store.SetActiveStudyLanguage(t.Context(), s.alice.ID, "it"))
	return fixture
}

func TestAnalysisExportWritesGermanMultiwordTokenRangeLine(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	fixture := analyzeZumBook(t, s, "export-zum", zumMultiword)
	exports := newAnalysisExportRequester(t, s)

	document := exports.download(fixture.book.ID)
	require.Len(t, document.Sentences, 1)
	lines := document.Sentences[0].Lines
	sentence := testutil.CoNLLUSentence{Lines: lines}
	require.Equal(t, []string{"1", "2", "3-4", "3", "4", "5"}, sentence.LineIDs())
	t.Run("the range line carries the written form", func(t *testing.T) {
		require.Equal(t, testutil.CoNLLURange, lines[2].Kind)
		require.Equal(t, "zum", lines[2].Form)
	})
	t.Run("the words follow the range line", func(t *testing.T) {
		require.Equal(t, []string{"zu", "dem"}, []string{lines[3].Form, lines[4].Form})
	})
}

func TestAnalysisExportWritesItalianMultiwordTokenOverThreeWords(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	fixture := analyzeDirglieloBook(t, s, "export-dirglielo")
	exports := newAnalysisExportRequester(t, s)

	lines := exports.download(fixture.book.ID).Sentences[0].Lines
	sentence := testutil.CoNLLUSentence{Lines: lines}
	require.Equal(t, []string{"1", "2-4", "2", "3", "4", "5"}, sentence.LineIDs())
	t.Run("one range line covers the three words", func(t *testing.T) {
		require.Equal(t, testutil.CoNLLURange, lines[1].Kind)
		require.Equal(t, "dirglielo", lines[1].Form)
	})
	t.Run("SpaceAfter=No sits on the range line", func(t *testing.T) {
		require.Equal(t, "No", lines[1].Misc["SpaceAfter"])
	})
	t.Run("the words of the range carry no SpaceAfter", func(t *testing.T) {
		var marked []string
		for _, word := range sentence.Words() {
			if _, ok := word.Misc["SpaceAfter"]; ok {
				marked = append(marked, word.ID)
			}
		}
		require.Empty(t, marked)
	})
}

func TestAnalysisExportWithoutMultiwordTokensWritesNoRangeLine(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	fixture := analyzeZumBook(t, s, "export-one-word", zumOneWord)
	exports := newAnalysisExportRequester(t, s)

	document := exports.download(fixture.book.ID)
	require.Len(t, document.Sentences, 1)
	require.Equal(t, []string{"1", "2", "3", "4"}, (testutil.CoNLLUSentence{Lines: document.Sentences[0].Lines}).LineIDs())
}

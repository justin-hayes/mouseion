//go:build integration

package webapp

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// exportWord is one expected token of the analyzed fixture: the analyzer's
// output the CoNLL-U file must carry back.
type exportWord struct {
	surface, lemma, canonical, upos, deprel string
	// head is the 1-based head within the sentence, 0 for the root.
	head int
	// morphology is what the analyzer reports; feats is the sorted FEATS column.
	morphology map[string]string
	feats      string
}

// exportSentences are the fixture's four sentences, two per Reading unit, keyed
// by the sentence text the analyzer finds in the unit.
var exportSentences = []struct {
	text  string
	words []exportWord
}{
	{"Kapitel eins", []exportWord{
		{surface: "Kapitel", lemma: "Kapitel", canonical: "kapitel", upos: "NOUN", deprel: "root", head: 0, morphology: map[string]string{"Number": "Sing", "Gender": "Neut", "Case": "Nom"}, feats: "Case=Nom|Gender=Neut|Number=Sing"},
		{surface: "eins", lemma: "eins", canonical: "eins", upos: "NUM", deprel: "nummod", head: 1},
	}},
	{"Dies ist Haupttext eins.", []exportWord{
		{surface: "Dies", lemma: "dies", canonical: "dies", upos: "PRON", deprel: "nsubj", head: 3, morphology: map[string]string{"Case": "Nom", "PronType": "Dem", "Gender": "Neut"}, feats: "Case=Nom|Gender=Neut|PronType=Dem"},
		{surface: "ist", lemma: "sein", canonical: "sein", upos: "AUX", deprel: "cop", head: 3, morphology: map[string]string{"Mood": "Ind", "VerbForm": "Fin", "Tense": "Pres"}, feats: "Mood=Ind|Tense=Pres|VerbForm=Fin"},
		{surface: "Haupttext", lemma: "Haupttext", canonical: "haupttext", upos: "NOUN", deprel: "root", head: 0},
		{surface: "eins", lemma: "eins", canonical: "eins", upos: "NUM", deprel: "nummod", head: 3},
	}},
	{"Kapitel zwei", []exportWord{
		{surface: "Kapitel", lemma: "Kapitel", canonical: "kapitel", upos: "NOUN", deprel: "root", head: 0},
		{surface: "zwei", lemma: "zwei", canonical: "zwei", upos: "NUM", deprel: "nummod", head: 1},
	}},
	{"Dies ist Haupttext zwei.", []exportWord{
		{surface: "Dies", lemma: "dies", canonical: "dies", upos: "PRON", deprel: "nsubj", head: 3},
		{surface: "ist", lemma: "sein", canonical: "sein", upos: "AUX", deprel: "cop", head: 3},
		{surface: "Haupttext", lemma: "Haupttext", canonical: "haupttext", upos: "NOUN", deprel: "root", head: 0},
		{surface: "zwei", lemma: "zwei", canonical: "zwei", upos: "NUM", deprel: "nummod", head: 3},
	}},
}

// exportAnalyzer returns the fixture's sentences for each unit it is given,
// with source-relative rune offsets and the surface stripped of punctuation.
func exportAnalyzer() *analyzertest.Fake {
	return &analyzertest.Fake{AnalyzeFunc: func(_ context.Context, req analyzer.AnalyzeRequest) (analyzer.Result, error) {
		text := []rune(req.Document.Text)
		var sentences []analyzer.Sentence
		for _, expected := range exportSentences {
			start := strings.Index(req.Document.Text, expected.text)
			if start < 0 {
				continue
			}
			start = len([]rune(req.Document.Text[:start]))
			sentence := analyzer.Sentence{Text: expected.text, Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, StartOffset: uint64(start), EndOffset: uint64(start + len([]rune(expected.text)))}}
			cursor := start
			for index, word := range expected.words {
				found := strings.Index(string(text[cursor:]), word.surface)
				from := cursor + len([]rune(string(text[cursor:])[:found]))
				to := from + len([]rune(word.surface))
				cursor = to
				head := uint32(word.head - 1) //nolint:gosec // a root is its own head below
				if word.head == 0 {
					head = uint32(index)
				}
				sentence.Tokens = append(sentence.Tokens, analyzer.Token{
					Surface: word.surface, RawLemma: word.lemma, CanonicalLemma: word.canonical, UPOS: word.upos,
					Dependency: word.deprel, Head: head, Morphology: word.morphology,
					Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, StartOffset: uint64(from), EndOffset: uint64(to)},
				})
			}
			sentences = append(sentences, sentence)
		}
		return analyzer.Result{
			SchemaVersion: "1.0.0", Language: req.Language,
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "export-fixture", AnalyzerVersion: "7"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "casefold", Version: "3"},
			Sentences:            sentences,
		}, nil
	}}
}

type analysisExportHarness struct {
	t       *testing.T
	ctx     context.Context
	store   *persistence.PostgresStore
	h       http.Handler
	alice   domain.User
	cookies []*http.Cookie
	book    domain.Book
}

// newAnalysisExportHarness analyzes the fixture EPUB through the real analysis
// client and a fake analyzer, then serves it through the web application.
func newAnalysisExportHarness(t *testing.T) *analysisExportHarness {
	t.Helper()
	t.Setenv("MOUSEION_SECRET", "analysis-export-integration-secret-0123456789")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	client, err := analysis.NewClient(store.Pool(), exportAnalyzer(), analyzertest.ReadyDepparseCapabilityProvider())
	require.NoError(t, err)
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "analysis client", client.Stop)
	service := analysis.NewService(store.Pool(), client)

	alice := createAccount(t, ctx, store, "export-alice", "alice-password")
	imported, err := epub.NewService(store).Import(ctx, alice.ID, "de", testutil.ZipDirectory(t, "../epub/testfixtures/epub3-main-text"))
	require.NoError(t, err)
	handle, err := service.SubmitAnalysis(ctx, alice.ID, imported.Source.ID)
	require.NoError(t, err)
	status, err := service.Wait(ctx, alice.ID, handle.ID)
	require.NoError(t, err)
	require.Equal(t, rivertype.JobStateCompleted, status.State)

	authService := auth.New(store, time.Hour)
	deps := storeDependencies(store)
	deps.AnalysisExport = store
	h := New(Services{
		Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: deps,
		Analysis: service, Capabilities: readyGerman(), SessionLifetime: time.Hour,
	})
	cookies, _ := loginCookies(t, h, alice.Username, "alice-password")
	books, err := store.ListMyBooks(ctx, alice.ID)
	require.NoError(t, err)
	require.Len(t, books, 1)
	return &analysisExportHarness{t: t, ctx: ctx, store: store, h: h, alice: alice, cookies: cookies, book: books[0]}
}

func (a *analysisExportHarness) download(cookies []*http.Cookie) (string, int, http.Header) {
	a.t.Helper()
	response := getAs(a.t, a.h, "/books/"+a.book.ID+"/analysis.conllu", cookies)
	return response.Body.String(), response.Code, response.Header()
}

func TestBookDetailOffersTheAnalysisDownloadAndServesTheStoredAnalysisAsCoNLLU(t *testing.T) {
	a := newAnalysisExportHarness(t)

	detail := getAs(t, a.h, bookDetailURL(a.book.ID), a.cookies)
	require.Equal(t, http.StatusOK, detail.Code)
	assert.Contains(t, detail.Body.String(), `href="/books/`+a.book.ID+`/analysis.conllu"`)
	assert.Contains(t, detail.Body.String(), "Download analysis (CoNLL-U)")

	body, code, header := a.download(a.cookies)
	require.Equal(t, http.StatusOK, code, body)
	assert.Equal(t, "text/plain; charset=utf-8", header.Get("Content-Type"))
	assert.Equal(t, "private, no-cache", header.Get("Cache-Control"))
	assert.Equal(t, `attachment; filename="Main Text Fixture.conllu"`, header.Get("Content-Disposition"))

	document := testutil.ParseCoNLLU(t, body)
	require.Len(t, document.Sentences, len(exportSentences))

	first := document.Sentences[0]
	var analyzerName, analyzerVersion, configIdentity string
	require.NoError(t, a.store.Pool().QueryRow(a.ctx, `SELECT analyzer_name, analyzer_version, config_identity FROM analysis_runs WHERE owner_id=$1 AND state='completed'`, a.alice.ID).Scan(&analyzerName, &analyzerVersion, &configIdentity))
	for key, want := range map[string]string{"language": "de", "analyzer": analyzerName + " " + analyzerVersion, "config_identity": configIdentity, "normalization": "casefold 3", "syntax": "ud"} {
		got, ok := first.Comment(key)
		assert.True(t, ok, "header comment %q", key)
		assert.Equal(t, want, got, "header comment %q", key)
	}

	var units []string
	for index, sentence := range document.Sentences {
		expected := exportSentences[index]
		if unit, ok := sentence.Comment("newdoc id"); ok {
			units = append(units, unit)
		}
		sentID, ok := sentence.Comment("sent_id")
		require.True(t, ok)
		assert.NotContains(t, sentID, " ")
		text, ok := sentence.Comment("text")
		require.True(t, ok)
		assert.Equal(t, expected.text, text)

		words := sentence.Words()
		require.Len(t, words, len(expected.words), expected.text)
		for position, word := range words {
			want := expected.words[position]
			feats := want.feats
			if feats == "" {
				feats = "_"
			}
			assert.Equal(t, strconv.Itoa(position+1), word.ID)
			assert.Equal(t, want.surface, word.Form)
			assert.Equal(t, want.lemma, word.Lemma)
			assert.Equal(t, want.upos, word.UPOS)
			assert.Equal(t, "_", word.XPOS)
			assert.Equal(t, feats, word.Feats)
			assert.Equal(t, want.head, word.Head)
			assert.Equal(t, want.deprel, word.DepRel)
			assert.Equal(t, "_", word.Deps)
			assert.Equal(t, want.canonical, word.Misc["CanonicalLemma"])

			// The offsets locate the token in the sentence text.
			bounds := strings.Split(word.Misc["TokenRange"], ":")
			require.Len(t, bounds, 2, word.Misc["TokenRange"])
			start, err := strconv.Atoi(bounds[0])
			require.NoError(t, err)
			end, err := strconv.Atoi(bounds[1])
			require.NoError(t, err)
			origin := sentenceOrigin(t, sentence)
			assert.Equal(t, want.surface, string([]rune(text)[start-origin:end-origin]))

			// SpaceAfter=No only where the text continues without a space.
			rest := []rune(text)[end-origin:]
			_, noSpace := word.Misc["SpaceAfter"]
			assert.Equal(t, len(rest) > 0 && rest[0] != ' ', noSpace, "%s: SpaceAfter on %q", expected.text, want.surface)
		}
	}
	assert.Len(t, units, 2, "one newdoc per Reading unit")
	assert.NotEqual(t, units[0], units[1])
	assert.Contains(t, body, "SpaceAfter=No")
}

func sentenceOrigin(t *testing.T, sentence testutil.CoNLLUSentence) int {
	t.Helper()
	value, ok := sentence.Comment("source_range")
	require.True(t, ok)
	start, _, _ := strings.Cut(value, ":")
	origin, err := strconv.Atoi(start)
	require.NoError(t, err)
	return origin
}

func TestAnalysisDownloadIsOwnerScopedAndNeedsAPublishedAnalysis(t *testing.T) {
	a := newAnalysisExportHarness(t)
	bob := createAccount(t, a.ctx, a.store, "export-bob", "bob-password")
	bobCookies, _ := loginCookies(t, a.h, bob.Username, "bob-password")
	_, code, _ := a.download(bobCookies)
	assert.Equal(t, http.StatusNotFound, code, "another learner's Book is not found")

	unknown := getAs(t, a.h, "/books/00000000-0000-0000-0000-000000000000/analysis.conllu", a.cookies)
	assert.Equal(t, http.StatusNotFound, unknown.Code)

	// A Book whose published analysis is withdrawn offers and serves nothing.
	_, err := a.store.Pool().Exec(a.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, a.alice.ID, a.book.ID)
	require.NoError(t, err)
	_, code, _ = a.download(a.cookies)
	assert.Equal(t, http.StatusNotFound, code)
	detail := getAs(t, a.h, bookDetailURL(a.book.ID), a.cookies)
	require.Equal(t, http.StatusOK, detail.Code)
	assert.NotContains(t, detail.Body.String(), "analysis.conllu")
}

func TestAnalysisDownloadReflectsThePublishedAnalysisWhileANewerRunIsInProgress(t *testing.T) {
	a := newAnalysisExportHarness(t)
	before, code, _ := a.download(a.cookies)
	require.Equal(t, http.StatusOK, code)

	_, err := a.store.Pool().Exec(a.ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state)
		SELECT owner_id,source_material_id,content_revision_id,snapshot_id,'newer-analyzer','9','newer','running' FROM analysis_runs WHERE owner_id=$1 AND state='completed'`, a.alice.ID)
	require.NoError(t, err)

	after, code, _ := a.download(a.cookies)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, before, after)
	assert.NotContains(t, after, "newer-analyzer")
}

// decide records one learner decision on the n-th occurrence of "Haupttext"
// in the Book's published analysis.
func (a *analysisExportHarness) decide(n int, decision domain.LemmaReviewDecision) {
	a.t.Helper()
	occurrences, err := a.store.ListLemmaReviewOccurrences(a.ctx, a.alice.ID, a.book.ID, "Haupttext")
	require.NoError(a.t, err)
	require.Greater(a.t, len(occurrences), n)
	decision.Occurrence = occurrences[n]
	require.NoError(a.t, a.store.PutLemmaDecisions(a.ctx, []domain.LemmaReviewDecision{decision}))
}

// wordsOf returns every exported word with the given form, in file order.
func wordsOf(t *testing.T, body, form string) []testutil.CoNLLULine {
	t.Helper()
	var found []testutil.CoNLLULine
	for _, sentence := range testutil.ParseCoNLLU(t, body).Sentences {
		for _, word := range sentence.Words() {
			if word.Form == form {
				found = append(found, word)
			}
		}
	}
	return found
}

func TestAnalysisDownloadCarriesLearnerDecisionsBesideTheRawLemma(t *testing.T) {
	a := newAnalysisExportHarness(t)
	a.decide(0, domain.LemmaReviewDecision{CanonicalLemma: "haupttexte", NormalizationProfile: "casefold", NormalizationVersion: "3"})
	a.decide(1, domain.LemmaReviewDecision{Excluded: true})

	body, code, _ := a.download(a.cookies)
	require.Equal(t, http.StatusOK, code, body)

	texts := wordsOf(t, body, "Haupttext")
	require.Len(t, texts, 2)
	corrected, excluded := texts[0], texts[1]
	assert.Equal(t, "Haupttext", corrected.Lemma, "LEMMA stays the analyzer's raw lemma")
	assert.Equal(t, "haupttexte", corrected.Misc["EffectiveLemma"])
	assert.NotContains(t, corrected.Misc, "Excluded")
	assert.Equal(t, "Haupttext", excluded.Lemma)
	assert.Equal(t, "Yes", excluded.Misc["Excluded"])
	assert.NotContains(t, excluded.Misc, "EffectiveLemma")

	document := testutil.ParseCoNLLU(t, body)
	decided := 0
	for _, sentence := range document.Sentences {
		for _, word := range sentence.Words() {
			_, hasEffective := word.Misc["EffectiveLemma"]
			_, hasExcluded := word.Misc["Excluded"]
			if hasEffective || hasExcluded {
				decided++
			}
		}
	}
	assert.Equal(t, 2, decided, "words without a decision carry neither key")
}

func TestAnalysisDownloadOmitsADecisionThatNoLongerMatchesThePublishedAnalysis(t *testing.T) {
	a := newAnalysisExportHarness(t)
	a.decide(0, domain.LemmaReviewDecision{CanonicalLemma: "haupttexte", NormalizationProfile: "casefold", NormalizationVersion: "3"})
	a.decide(1, domain.LemmaReviewDecision{Excluded: true})

	// The spans the decisions were made on no longer hold a token.
	_, err := a.store.Pool().Exec(a.ctx, `UPDATE occurrence_lemma_corrections SET start_offset = start_offset + 1000, end_offset = end_offset + 1000 WHERE owner_id=$1 AND book_id=$2`, a.alice.ID, a.book.ID)
	require.NoError(t, err)

	body, code, _ := a.download(a.cookies)
	require.Equal(t, http.StatusOK, code, body)
	assert.NotContains(t, body, "EffectiveLemma")
	assert.NotContains(t, body, "Excluded")
}

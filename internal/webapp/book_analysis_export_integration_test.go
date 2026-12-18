//go:build integration

package webapp

import (
	"context"
	"errors"
	"net/http"
	"slices"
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

// exportSentences are the fixture's four sentences, two per readable unit, keyed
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
					Surface: word.surface, RawLemma: word.lemma, CanonicalLemma: word.canonical, UPOS: domain.UPOS(word.upos),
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
	service *analysis.Service
}

// newAnalysisExportHarness analyzes the fixture EPUB through the real analysis
// client and a fake analyzer, then serves it through the web application.
func newAnalysisExportHarness(t *testing.T) *analysisExportHarness {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	client, err := analysis.NewClient(store.Pool(), store, exportAnalyzer(), analyzertest.ReadyDepparseCapabilityProvider(), time.Now)
	require.NoError(t, err)
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "analysis client", client.Stop)
	service := analysis.NewService(store.Pool(), client)

	alice := createAccount(t, ctx, store, "export-alice", "alice-password")
	imported, err := epub.NewService(store, time.Now).Import(ctx, alice.ID, "de", testutil.ZipDirectory(t, "../epub/testfixtures/epub3-main-text"))
	require.NoError(t, err)
	handle, err := service.SubmitAnalysis(ctx, alice.ID, imported.Source.ID)
	require.NoError(t, err)
	status, err := service.Wait(ctx, alice.ID, handle.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, status.State)

	a := &analysisExportHarness{t: t, ctx: ctx, store: store, alice: alice, service: service}
	a.h = a.handler(store)
	cookies, _ := loginCookies(t, a.h, alice.Username, "alice-password")
	books, err := store.ListMyBooks(ctx, alice.ID)
	require.NoError(t, err)
	require.Len(t, books, 1)
	a.cookies, a.book = cookies, books[0]
	return a
}

// handler serves the web application with the given store behind the export.
func (a *analysisExportHarness) handler(export BookAnalysisExportStore) http.Handler {
	authService := auth.New(a.store, time.Hour, time.Now)
	deps := storeDependencies(a.store)
	deps.AnalysisExport = export
	return New(Services{
		Clock: time.Now,
		Auth:  authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: deps,
		Analysis: a.service, Capabilities: readyGerman(), SessionLifetime: time.Hour,
	})
}

func (a *analysisExportHarness) download(cookies []*http.Cookie) (string, int, http.Header) {
	a.t.Helper()
	response := getAs(a.t, a.h, "/books/"+a.book.ID+"/analysis.conllu", cookies)
	return response.Body.String(), response.Code, response.Header()
}

// exportedRow is one word of the export, or of the stored analysis, in the
// columns the two must agree on.
type exportedRow struct {
	Unit, SentenceText, SourceRange string
	ID                              int
	Form, Lemma, Canonical, UPOS    string
	Feats, DepRel, TokenRange       string
	Head                            int
	SpaceAfterNo                    bool
}

// publishedRun is the run the Book's published analysis points at.
func (a *analysisExportHarness) publishedRun() string {
	a.t.Helper()
	var runID string
	require.NoError(a.t, a.store.Pool().QueryRow(a.ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, a.alice.ID, a.book.ID).Scan(&runID))
	return runID
}

// storedRows reads the published run's corpus rows, the source of truth the
// export must reproduce.
func (a *analysisExportHarness) storedRows() []exportedRow {
	a.t.Helper()
	rows, err := a.store.Pool().Query(a.ctx, `
		SELECT s.unit_id, s.sentence_text, s.start_offset, s.end_offset, t.token_ordinal, t.surface, t.raw_lemma,
		       t.canonical_lemma, t.upos, t.morphology, t.dependency, t.head, t.start_offset, t.end_offset
		FROM corpus_sentences s JOIN corpus_tokens t ON t.owner_id=s.owner_id AND t.analysis_run_id=s.analysis_run_id AND t.sentence_ordinal=s.sentence_ordinal
		WHERE s.owner_id=$1 AND s.analysis_run_id=$2
		ORDER BY s.sentence_ordinal, t.token_ordinal`, a.alice.ID, a.publishedRun())
	require.NoError(a.t, err)
	defer rows.Close()
	var stored []exportedRow
	for rows.Next() {
		var row exportedRow
		var sentenceStart, sentenceEnd, ordinal, head, start, end int64
		var morphology map[string]string
		require.NoError(a.t, rows.Scan(&row.Unit, &row.SentenceText, &sentenceStart, &sentenceEnd, &ordinal, &row.Form, &row.Lemma,
			&row.Canonical, &row.UPOS, &morphology, &row.DepRel, &head, &start, &end))
		row.ID = int(ordinal) + 1
		row.Head = int(head) + 1
		if head == ordinal {
			row.Head = 0
		}
		row.SourceRange = strconv.FormatInt(sentenceStart, 10) + ":" + strconv.FormatInt(sentenceEnd, 10)
		row.TokenRange = strconv.FormatInt(start, 10) + ":" + strconv.FormatInt(end, 10)
		row.Feats = sortedFeats(morphology)
		rest := []rune(row.SentenceText)[min(int(end-sentenceStart), len([]rune(row.SentenceText))):]
		row.SpaceAfterNo = len(rest) > 0 && rest[0] != ' '
		stored = append(stored, row)
	}
	require.NoError(a.t, rows.Err())
	return stored
}

// sortedFeats is the FEATS column of a morphology: attributes by name.
func sortedFeats(morphology map[string]string) string {
	var pairs []string
	for name, value := range morphology {
		pairs = append(pairs, name+"="+value)
	}
	if len(pairs) == 0 {
		return "_"
	}
	slices.SortFunc(pairs, func(x, y string) int { return strings.Compare(strings.ToLower(x), strings.ToLower(y)) })
	return strings.Join(pairs, "|")
}

// exportedRows flattens a parsed export into the same rows as storedRows.
func exportedRows(t *testing.T, document testutil.CoNLLUDocument) []exportedRow {
	t.Helper()
	var rows []exportedRow
	unit := ""
	for _, sentence := range document.Sentences {
		if id, ok := sentence.Comment("newdoc id"); ok {
			unit = id
		}
		text, _ := sentence.Comment("text")
		sourceRange, _ := sentence.Comment("source_range")
		for _, word := range sentence.Words() {
			id, err := strconv.Atoi(word.ID)
			require.NoError(t, err)
			_, noSpace := word.Misc["SpaceAfter"]
			rows = append(rows, exportedRow{
				Unit: unit, SentenceText: text, SourceRange: sourceRange, ID: id, Form: word.Form, Lemma: word.Lemma,
				Canonical: word.Misc["CanonicalLemma"], UPOS: string(word.UPOS), Feats: word.Feats, DepRel: word.DepRel,
				TokenRange: word.Misc["TokenRange"], Head: word.Head, SpaceAfterNo: noSpace,
			})
		}
	}
	return rows
}

func TestAnalysisDownloadIsOfferedAndServesTheStoredAnalysisAsCoNLLU(t *testing.T) {
	t.Parallel()
	a := newAnalysisExportHarness(t)
	stored := a.storedRows()
	require.NotEmpty(t, stored)
	body, code, header := a.download(a.cookies)
	require.Equal(t, http.StatusOK, code, body)
	document := testutil.ParseCoNLLU(t, body)
	require.NotEmpty(t, document.Sentences)

	t.Run("the Book detail page links the download", func(t *testing.T) {
		detail := getAs(t, a.h, bookDetailURL(a.book.ID), a.cookies)
		require.Equal(t, http.StatusOK, detail.Code)
		require.Contains(t, detail.Body.String(), `href="/books/`+a.book.ID+`/analysis.conllu"`)
		require.Contains(t, detail.Body.String(), "Download analysis (CoNLL-U)")
	})
	t.Run("the response is a private plain-text attachment named after the Book", func(t *testing.T) {
		require.Equal(t, map[string]string{
			"Content-Type":        "text/plain; charset=utf-8",
			"Cache-Control":       "private, no-cache",
			"Content-Disposition": `attachment; filename="Main Text Fixture.conllu"`,
		}, map[string]string{
			"Content-Type":        header.Get("Content-Type"),
			"Cache-Control":       header.Get("Cache-Control"),
			"Content-Disposition": header.Get("Content-Disposition"),
		})
	})
	t.Run("the file header names the run, the pipeline identity and the syntax scheme", func(t *testing.T) {
		var name, version, config string
		require.NoError(t, a.store.Pool().QueryRow(a.ctx, `SELECT analyzer_name, analyzer_version, config_identity FROM analysis_runs WHERE owner_id=$1 AND id=$2`, a.alice.ID, a.publishedRun()).Scan(&name, &version, &config))
		first := document.Sentences[0]
		got := map[string]string{}
		for _, key := range []string{"language", "analyzer", "config_identity", "normalization", "syntax"} {
			got[key], _ = first.Comment(key)
		}
		require.Equal(t, map[string]string{"language": "de", "analyzer": name + " " + version, "config_identity": config, "normalization": "casefold 3", "syntax": "ud"}, got)
	})
	t.Run("an NLP-service analysis carries no source notice", func(t *testing.T) {
		require.NotContains(t, body, "# notice =")
	})
	t.Run("every stored word is exported, with its columns, in order", func(t *testing.T) {
		require.Equal(t, stored, exportedRows(t, document))
	})
	t.Run("newdoc starts each readable unit once", func(t *testing.T) {
		var want []string
		for _, row := range stored {
			if len(want) == 0 || want[len(want)-1] != row.Unit {
				want = append(want, row.Unit)
			}
		}
		var got []string
		for _, sentence := range document.Sentences {
			if unit, ok := sentence.Comment("newdoc id"); ok {
				got = append(got, unit)
			}
		}
		require.Len(t, want, 2)
		require.Equal(t, want, got)
	})
	t.Run("FEATS sort by attribute name", func(t *testing.T) {
		var got, want []string
		rows := exportedRows(t, document)
		index := 0
		for _, expected := range exportSentences {
			for _, word := range expected.words {
				if word.feats != "" {
					want = append(want, word.feats)
					got = append(got, rows[index].Feats)
				}
				index++
			}
		}
		require.NotEmpty(t, want)
		require.Equal(t, want, got)
	})
	t.Run("DEPS and XPOS stay empty for a ud run", func(t *testing.T) {
		var got []string
		for _, sentence := range document.Sentences {
			for _, word := range sentence.Lines {
				got = append(got, word.XPOS+" "+word.Deps)
			}
		}
		require.Equal(t, slices.Repeat([]string{"_ _"}, len(got)), got)
	})
}

func TestAnalysisDownloadIsOwnerScopedAndNeedsAPublishedAnalysis(t *testing.T) {
	t.Parallel()
	a := newAnalysisExportHarness(t)
	bob := createAccount(t, a.ctx, a.store, "export-bob", "bob-password")
	bobCookies, _ := loginCookies(t, a.h, bob.Username, "bob-password")

	t.Run("another learner's Book is not found", func(t *testing.T) {
		_, code, _ := a.download(bobCookies)
		require.Equal(t, http.StatusNotFound, code)
	})
	t.Run("an unknown Book is not found", func(t *testing.T) {
		unknown := getAs(t, a.h, "/books/00000000-0000-0000-0000-000000000000/analysis.conllu", a.cookies)
		require.Equal(t, http.StatusNotFound, unknown.Code)
	})
	t.Run("a Book whose published analysis is withdrawn offers and serves nothing", func(t *testing.T) {
		_, err := a.store.Pool().Exec(a.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, a.alice.ID, a.book.ID)
		require.NoError(t, err)
		_, code, _ := a.download(a.cookies)
		require.Equal(t, http.StatusNotFound, code)
		detail := getAs(t, a.h, bookDetailURL(a.book.ID), a.cookies)
		require.Equal(t, http.StatusOK, detail.Code)
		require.NotContains(t, detail.Body.String(), "analysis.conllu")
	})
}

type failingExport struct{ err error }

func (f failingExport) ExportBookAnalysis(context.Context, string, string, domain.AnalysisExportSink) error {
	return f.err
}

func TestAnalysisDownloadFailingBeforeTheFirstByteIsAnErrorNotAFile(t *testing.T) {
	t.Parallel()
	a := newAnalysisExportHarness(t)
	type result struct {
		code        int
		disposition string
		body        string
	}
	fetch := func(h http.Handler) result {
		response := getAs(t, h, "/books/"+a.book.ID+"/analysis.conllu", a.cookies)
		return result{response.Code, response.Header().Get("Content-Disposition"), response.Body.String()}
	}
	t.Run("a failed read says nothing was downloaded and what to do", func(t *testing.T) {
		got := fetch(a.handler(failingExport{err: errors.New("read published analysis header: connection reset")}))
		require.Equal(t, http.StatusInternalServerError, got.code)
		require.Empty(t, got.disposition)
		require.Contains(t, got.body, "nothing was downloaded")
		require.Contains(t, got.body, "Try again")
		require.NotContains(t, got.body, "connection reset", "the cause stays in the log")
	})
	t.Run("an analysis with no words is a conflict, not a header-only file", func(t *testing.T) {
		_, err := a.store.Pool().Exec(a.ctx, `DELETE FROM corpus_tokens WHERE owner_id=$1 AND analysis_run_id=$2`, a.alice.ID, a.publishedRun())
		require.NoError(t, err)
		got := fetch(a.h)
		require.Equal(t, http.StatusConflict, got.code)
		require.Empty(t, got.disposition)
		require.Contains(t, got.body, "no words to export")
		require.NotContains(t, got.body, "# generator")
	})
}

func TestAnalysisDownloadReflectsThePublishedAnalysisWhileANewerRunIsInProgress(t *testing.T) {
	t.Parallel()
	a := newAnalysisExportHarness(t)
	before, code, _ := a.download(a.cookies)
	require.Equal(t, http.StatusOK, code)

	_, err := a.store.Pool().Exec(a.ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state)
		SELECT owner_id,source_material_id,content_revision_id,snapshot_id,'newer-analyzer','9','newer','running' FROM analysis_runs WHERE owner_id=$1 AND state='completed'`, a.alice.ID)
	require.NoError(t, err)

	after, code, _ := a.download(a.cookies)
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, before, after)
	require.NotContains(t, after, "newer-analyzer")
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

// publishNewerRun clones the published run's corpus under a new completed run
// with another analyzer version and publishes it, as a finished Analysis
// update would. Learner decisions stay on the run they were made on.
func (a *analysisExportHarness) publishNewerRun(version string) {
	a.t.Helper()
	old, pool, owner := a.publishedRun(), a.store.Pool(), a.alice.ID
	var runID, corpusID string
	require.NoError(a.t, pool.QueryRow(a.ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at)
		SELECT owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,$3,'newer-'||$3,'completed',now() FROM analysis_runs WHERE owner_id=$1 AND id=$2 RETURNING id::text`, owner, old, version).Scan(&runID))
	require.NoError(a.t, pool.QueryRow(a.ctx, `INSERT INTO corpora(owner_id,source_material_id,artifact_hash,status,analysis_run_id,analyzable_token_count,distinct_lemma_count,sentence_count,normalized_token_count,empty_sentence_count,median_sentence_token_count,p90_sentence_token_count,long_sentence_count)
		SELECT owner_id,source_material_id,artifact_hash,'complete',$3,analyzable_token_count,distinct_lemma_count,sentence_count,normalized_token_count,empty_sentence_count,median_sentence_token_count,p90_sentence_token_count,long_sentence_count
		FROM corpora WHERE owner_id=$1 AND analysis_run_id=$2 RETURNING id::text`, owner, old, runID).Scan(&corpusID))
	for _, table := range []string{"corpus_sentences", "corpus_tokens"} {
		_, err := pool.Exec(a.ctx, `INSERT INTO `+table+` SELECT (jsonb_populate_record(NULL::`+table+`, to_jsonb(r) || jsonb_build_object('analysis_run_id',$3::text,'corpus_id',$4::text))).* FROM `+table+` r WHERE owner_id=$1 AND analysis_run_id=$2`, owner, old, runID, corpusID)
		require.NoError(a.t, err, table)
	}
	_, err := pool.Exec(a.ctx, `UPDATE analysis_runs SET corpus_id=$3 WHERE owner_id=$1 AND id=$2`, owner, runID, corpusID)
	require.NoError(a.t, err)
	_, err = pool.Exec(a.ctx, `UPDATE book_current_analyses SET analysis_run_id=$3 WHERE owner_id=$1 AND book_id=$2`, owner, a.book.ID, runID)
	require.NoError(a.t, err)
}

// decisionRow is a "Haupttext" word's learner-decision columns in the export.
type decisionRow struct {
	Lemma, Effective string
	Excluded         bool
}

// decisionRows lists every exported word of the form with its raw LEMMA and
// decision keys, in file order.
func decisionRows(t *testing.T, body, form string) []decisionRow {
	t.Helper()
	var found []decisionRow
	for _, sentence := range testutil.ParseCoNLLU(t, body).Sentences {
		for _, word := range sentence.Words() {
			if word.Form == form {
				found = append(found, decisionRow{Lemma: word.Lemma, Effective: word.Misc["EffectiveLemma"], Excluded: word.Misc["Excluded"] == "Yes"})
			}
		}
	}
	return found
}

func TestAnalysisDownloadCarriesLearnerDecisionsBesideTheRawLemma(t *testing.T) {
	t.Parallel()
	a := newAnalysisExportHarness(t)
	a.decide(0, domain.LemmaReviewDecision{CanonicalLemma: "haupttexte", NormalizationProfile: "casefold", NormalizationVersion: "3"})
	a.decide(1, domain.LemmaReviewDecision{Excluded: true})

	body, code, _ := a.download(a.cookies)
	require.Equal(t, http.StatusOK, code, body)

	t.Run("a correction and an exclusion sit beside the raw LEMMA", func(t *testing.T) {
		require.Equal(t, []decisionRow{
			{Lemma: "Haupttext", Effective: "haupttexte"},
			{Lemma: "Haupttext", Excluded: true},
		}, decisionRows(t, body, "Haupttext"))
	})
	t.Run("words without a decision carry neither key", func(t *testing.T) {
		var decided []string
		for _, sentence := range testutil.ParseCoNLLU(t, body).Sentences {
			for _, word := range sentence.Words() {
				_, effective := word.Misc["EffectiveLemma"]
				_, excluded := word.Misc["Excluded"]
				if effective || excluded {
					decided = append(decided, word.Form)
				}
			}
		}
		require.Equal(t, []string{"Haupttext", "Haupttext"}, decided)
	})
}

func TestAnalysisDownloadOmitsDecisionsThatDoNotBelongToThePublishedAnalysis(t *testing.T) {
	t.Parallel()
	t.Run("spans that no longer hold a token", func(t *testing.T) {
		a := newAnalysisExportHarness(t)
		a.decide(0, domain.LemmaReviewDecision{CanonicalLemma: "haupttexte", NormalizationProfile: "casefold", NormalizationVersion: "3"})
		a.decide(1, domain.LemmaReviewDecision{Excluded: true})
		_, err := a.store.Pool().Exec(a.ctx, `UPDATE occurrence_lemma_corrections SET start_offset = start_offset + 1000, end_offset = end_offset + 1000 WHERE owner_id=$1 AND book_id=$2`, a.alice.ID, a.book.ID)
		require.NoError(t, err)

		body, code, _ := a.download(a.cookies)
		require.Equal(t, http.StatusOK, code, body)
		require.Equal(t, []decisionRow{{Lemma: "Haupttext"}, {Lemma: "Haupttext"}}, decisionRows(t, body, "Haupttext"))
	})
	t.Run("decisions made on an older run when a newer run is published", func(t *testing.T) {
		a := newAnalysisExportHarness(t)
		a.decide(0, domain.LemmaReviewDecision{CanonicalLemma: "haupttexte", NormalizationProfile: "casefold", NormalizationVersion: "3"})
		a.decide(1, domain.LemmaReviewDecision{Excluded: true})
		a.publishNewerRun("8")

		body, code, _ := a.download(a.cookies)
		require.Equal(t, http.StatusOK, code, body)
		analyzerLine, _ := testutil.ParseCoNLLU(t, body).Sentences[0].Comment("analyzer")
		require.Equal(t, "mouseion-snapshot-analyzer 8", analyzerLine, "the export is the newer run")
		require.Equal(t, []decisionRow{{Lemma: "Haupttext"}, {Lemma: "Haupttext"}}, decisionRows(t, body, "Haupttext"))
	})
}

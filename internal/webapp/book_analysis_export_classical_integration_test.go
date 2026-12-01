//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/require"
)

// classicalExportBook prepares the first synthetic Work Book of an imported
// source through the real classical preparation worker and serves its CoNLL-U
// export through the web application. It returns the export body.
func classicalExportBook(t *testing.T, source preparationSource) (body, syntaxState string) {
	t.Helper()
	ctx, store, pool, h, service, client, _, fixture := preparationHarnessForSource(t, source, nil)
	learner := createAccount(t, ctx, store, "classical-export", "learner-password")
	cookies, csrf := loginCookies(t, h, learner.Username, "learner-password")
	addClassicalTestUnits(t, h, cookies, csrf, "synthetic-work-1", "synthetic-work-2")
	owned := booksByReadingUnit(t, store, learner.ID)
	firstID := owned[fixture.unitOneKey]
	require.NotEmpty(t, firstID)
	for _, id := range []string{firstID, owned[fixture.unitTwoKey]} {
		detail, err := store.GetBookDetail(ctx, learner.ID, id)
		require.NoError(t, err)
		moved := perform(t, h, http.MethodPost, "/library/books/"+id+"/to-read", url.Values{
			"csrf_token":        {csrf},
			"expected_revision": {strconv.FormatInt(detail.DispositionRevision, 10)},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, moved.Code, moved.Body.String())
	}
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "classical preparation client", client.Stop)
	waitForPreparedBooks(t, pool, learner.ID, 2)
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT r.syntax_state FROM book_current_analyses p JOIN analysis_runs r ON r.id = p.analysis_run_id
		WHERE p.owner_id=$1 AND p.book_id=$2`, learner.ID, firstID).Scan(&syntaxState))

	catalog, err := classical.NewCatalog(fixture.definitions)
	require.NoError(t, err)
	authService := auth.New(store, time.Hour)
	deps := storeDependencies(store)
	deps.AnalysisExport = store
	exporting := New(Services{
		Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: deps,
		Analysis: service, ClassicalPreparation: service, Classical: catalog,
		SessionLifetime: time.Hour,
	})
	exportCookies, _ := loginCookies(t, exporting, learner.Username, "learner-password")
	response := getAs(t, exporting, "/books/"+firstID+"/analysis.conllu", exportCookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	return response.Body.String(), syntaxState
}

func TestNativeAGDTExportWritesTheEllipsisGraphInDEPS(t *testing.T) {
	body, state := classicalExportBook(t, preparationSource{
		file: "oga-src-syntax.conllu", firstStart: "1.1.1", firstEnd: "1.1.3", firstWords: 11, secondStart: "2.1.1", secondEnd: "2.1.1", secondWords: 1,
		interpretation: ancientgreek.InterpretationVersionNativeAGDT,
	})
	require.Equal(t, "native_agdt", state)
	document := testutil.ParseCoNLLU(t, body)
	require.NotEmpty(t, document.Sentences)
	first := document.Sentences[0]

	t.Run("the header names the language, the AGDT scheme and the source notice", func(t *testing.T) {
		got := map[string]string{}
		for _, key := range []string{"syntax", "notice", "language"} {
			got[key], _ = first.Comment(key)
		}
		require.Equal(t, map[string]string{"syntax": "native_agdt", "notice": cardpolicy.GreekSourceNotice, "language": "grc"}, got)
	})

	// The elliptical sentence: two unprinted nodes sit between the first and
	// second printed words, in source order. A printed word whose head is an
	// unprinted node takes the nearest printed ancestor (here none, so 0) as its
	// basic HEAD and names the node in DEPS.
	type row struct{ id, form, head, deprel, deps string }
	rowsOf := func(sentence testutil.CoNLLUSentence) []row {
		var rows []row
		for _, line := range sentence.Lines {
			head := "_"
			if line.Head >= 0 {
				head = strconv.Itoa(line.Head)
			}
			rows = append(rows, row{line.ID, line.Form, head, line.DepRel, line.Deps})
		}
		return rows
	}
	t.Run("an elliptical sentence writes its unprinted nodes as empty nodes", func(t *testing.T) {
		require.Equal(t, []row{
			{"1", "Κῦρος", "0", "SBJ", "1.1:SBJ"},
			{"1.1", "_", "_", "_", "0:PRED"},
			{"1.2", "_", "_", "_", "1.1:OBJ"},
			{"2", "ἄνδρας", "0", "ATR", "1.2:ATR"},
			{"3", ";", "0", "AuxK", "1.1:AuxK"},
		}, rowsOf(first))
	})
	t.Run("a sentence with no unprinted node keeps DEPS _ and its AGDT relations", func(t *testing.T) {
		require.Equal(t, []row{
			{"1", ",", "0", "AuxK", "_"},
			{"2", "λέγει", "1", "PRED", "_"},
		}, rowsOf(document.Sentences[1]))
	})
	t.Run("an imported run writes no Named entities", func(t *testing.T) {
		var marked []string
		for _, sentence := range document.Sentences {
			for _, word := range sentence.Words() {
				if ne, ok := word.Misc["NE"]; ok {
					marked = append(marked, word.ID+"="+ne)
				}
			}
		}
		require.Empty(t, marked, "an imported analysis has no entities")
	})
}

func TestImportedExportCarriesHeadwordsAndLexicalDiscriminators(t *testing.T) {
	body, _ := classicalExportBook(t, preparationSource{
		file: "oga-src-book1.conllu", firstStart: "1.1.1", firstEnd: "1.1.2", firstWords: 4, secondStart: "2.1.1", secondEnd: "2.1.1", secondWords: 2,
	})
	document := testutil.ParseCoNLLU(t, body)
	type row struct{ form, lemma, headword, discriminator string }
	var got []row
	for _, sentence := range document.Sentences {
		for _, word := range sentence.Words() {
			got = append(got, row{word.Form, word.Lemma, word.Misc["Headword"], word.Misc["LexicalDiscriminator"]})
		}
	}
	// LEMMA is the raw source lemma, homograph number included; a lemma with
	// no homograph number has a headword and no discriminator.
	require.Equal(t, []row{
		{"λέγει", "λέγω1", "λέγω", "morpheus:1"},
		{"Κῦρος", "κῦρος", "κῦρος", ""},
		{"·", "·", "·", ""},
		{"καὶ", "καί", "καί", ""},
		{"λέγουσι", "λέγω2", "λέγω", "morpheus:2"},
		{";", ";", ";", ""},
		{"λέγει", "λέγω", "λέγω", ""},
		{"Κῦρος", "κῦρος", "κῦρος", ""},
		{"λέλυκε", "λύω", "λύω", ""},
		{"λύειν", "λύω", "λύω", ""},
	}, got)
}

func TestImportedClassicalExportCarriesTheAGDTNativeTag(t *testing.T) {
	body, _ := classicalExportBook(t, preparationSource{
		file: "oga-src-book1.conllu", firstStart: "1.1.1", firstEnd: "1.1.2", firstWords: 4, secondStart: "2.1.1", secondEnd: "2.1.1", secondWords: 2,
	})
	document := testutil.ParseCoNLLU(t, body)
	require.NotEmpty(t, document.Sentences)
	t.Run("the header names the AGDT tagset", func(t *testing.T) {
		tagset, ok := document.Sentences[0].Comment("tagset")
		require.True(t, ok, "an imported analysis records its tagset")
		require.Equal(t, ancientgreek.NativeTagSchemeAGDT, tagset)
	})
	t.Run("every word carries the source Native tag in XPOS", func(t *testing.T) {
		var got []string
		for _, sentence := range document.Sentences {
			for _, word := range sentence.Words() {
				got = append(got, word.XPOS)
			}
		}
		// The Native tags of the two exported sentences of oga-src-book1.conllu,
		// verbatim.
		require.Equal(t, []string{
			"v3spia---", "n-s---mn-", "u--------", "c--------", "v3ppia---", "u--------",
			"v3spia---", "n-s---mn-", "v3sria---", "v--pna---",
		}, got)
	})
}

func TestAbsentSyntaxExportWritesNoHeadsOrRelations(t *testing.T) {
	legacy := &legacyGreekWriter{}
	legacy.legacy.Store(true)
	body, state := classicalExportBook(t, preparationSource{
		file: "oga-src-syntax.conllu", firstStart: "1.1.1", firstEnd: "1.1.3", firstWords: 11, secondStart: "2.1.1", secondEnd: "2.1.1", secondWords: 1,
		interpretation: ancientgreek.InterpretationVersionNativeAGDT,
		wrapWriter:     func(next ancientgreek.ImportWriter) ancientgreek.ImportWriter { legacy.next = next; return legacy },
	})
	require.Equal(t, "absent", state)
	document := testutil.ParseCoNLLU(t, body)
	require.NotEmpty(t, document.Sentences)
	t.Run("the header names the absent scheme", func(t *testing.T) {
		syntax, _ := document.Sentences[0].Comment("syntax")
		require.Equal(t, "absent", syntax)
	})
	t.Run("no line carries a head, a relation or a graph", func(t *testing.T) {
		type columns struct {
			head   int
			deprel string
			deps   string
		}
		var got, want []columns
		for _, sentence := range document.Sentences {
			for _, line := range sentence.Lines {
				got = append(got, columns{line.Head, line.DepRel, line.Deps})
				want = append(want, columns{-1, "_", "_"})
			}
		}
		require.Equal(t, want, got)
	})
}

// TestLatinImportedExportCarriesTheLatinNoticeOnlyForAnImportedAnalysis seeds a
// Latin Book's published run, first as the NLP service would write it and then
// as the classical import does.
func TestLatinImportedExportCarriesTheLatinNoticeOnlyForAnImportedAnalysis(t *testing.T) {
	t.Setenv("MOUSEION_SECRET", "latin-export-integration-secret-0123456789")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	learner := createAccount(t, ctx, store, "latin-export", "learner-password")
	book, _, corpus := seedAnalyzedBookIn(t, ctx, store, "la", learner.ID, "gallia", "Gallia", []domain.LemmaOccurrence{{Language: "la", CanonicalLemma: "dico", UPOS: "VERB", OccurrenceCount: 1}})
	var runID string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, learner.ID, book.ID).Scan(&runID))
	testutil.SeedCorpusSentence(t, ctx, store.Pool(), learner.ID, corpus.ID, "la", runID, domain.EPUBUnitID(0, "gallia"), 0, 0,
		testutil.CorpusSentence("la", testutil.CorpusWord{Lemma: "dico", UPOS: "VERB", Occurrences: 1}))

	authService := auth.New(store, time.Hour)
	deps := storeDependencies(store)
	deps.AnalysisExport = store
	h := New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: deps, Capabilities: readyLatin(), SessionLifetime: time.Hour})
	cookies, _ := loginCookies(t, h, learner.Username, "learner-password")
	download := func() testutil.CoNLLUSentence {
		response := getAs(t, h, "/books/"+book.ID+"/analysis.conllu", cookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		return testutil.ParseCoNLLU(t, response.Body.String()).Sentences[0]
	}

	t.Run("an NLP-service analysis carries no notice", func(t *testing.T) {
		_, ok := download().Comment("notice")
		require.False(t, ok)
	})
	t.Run("an imported analysis carries the Latin notice", func(t *testing.T) {
		_, err := store.Pool().Exec(ctx, `UPDATE analysis_runs SET analyzer_name=$3 WHERE owner_id=$1 AND id=$2`, learner.ID, runID, ancientgreek.ImportAnalyzerName)
		require.NoError(t, err)
		first := download()
		got := map[string]string{}
		for _, key := range []string{"language", "notice"} {
			got[key], _ = first.Comment(key)
		}
		require.Equal(t, map[string]string{"language": "la", "notice": cardpolicy.LatinSourceNotice}, got)
	})
}

//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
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
		CatalogueSync: fixtures.NewCatalogueSync(fixtures.NewStore()), SessionLifetime: time.Hour,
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

	syntax, _ := first.Comment("syntax")
	assert.Equal(t, "native_agdt", syntax)
	notice, ok := first.Comment("notice")
	assert.True(t, ok)
	assert.Equal(t, cardpolicy.GreekSourceNotice, notice)
	language, _ := first.Comment("language")
	assert.Equal(t, "grc", language)

	// The elliptical sentence: two unprinted nodes sit between the first and
	// second printed words, in source order. A printed word whose head is an
	// unprinted node takes the nearest printed ancestor (here none, so 0) as its
	// basic HEAD and names the node in DEPS.
	type row struct{ id, head, deprel, deps string }
	var got []row
	for _, line := range first.Lines {
		head := "_"
		if line.Head >= 0 {
			head = strconv.Itoa(line.Head)
		}
		got = append(got, row{line.ID, head, line.DepRel, line.Deps})
	}
	assert.Equal(t, []row{
		{"1", "0", "SBJ", "1.1:SBJ"},
		{"1.1", "_", "_", "0:PRED"},
		{"1.2", "_", "_", "1.1:OBJ"},
		{"2", "0", "ATR", "1.2:ATR"},
		{"3", "0", "AuxK", "1.1:AuxK"},
	}, got)
	words := first.Words()
	require.Len(t, words, 3)
	assert.Equal(t, "Κῦρος", words[0].Form)
	assert.Equal(t, "ἄνδρας", words[1].Form)
	for _, line := range first.Lines {
		if line.Kind == testutil.CoNLLUEmpty {
			assert.Equal(t, "_", line.Form)
		}
	}

	// A sentence with no unprinted node keeps DEPS _ and its AGDT relations.
	second := document.Sentences[1]
	for _, word := range second.Words() {
		assert.Equal(t, "_", word.Deps)
	}
	assert.Equal(t, "AuxK", second.Words()[0].DepRel)
	assert.Equal(t, 0, second.Words()[0].Head)
	assert.Equal(t, 1, second.Words()[1].Head)
}

func TestImportedExportCarriesHeadwordsAndLexicalDiscriminators(t *testing.T) {
	body, _ := classicalExportBook(t, preparationSource{
		file: "oga-src-book1.conllu", firstStart: "1.1.1", firstEnd: "1.1.2", firstWords: 4, secondStart: "2.1.1", secondEnd: "2.1.1", secondWords: 2,
	})
	document := testutil.ParseCoNLLU(t, body)
	first := document.Sentences[0].Words()[0]
	assert.Equal(t, "λέγει", first.Form)
	assert.Equal(t, "λέγω1", first.Lemma, "LEMMA is the raw source lemma")
	assert.Equal(t, "λέγω", first.Misc["Headword"])
	assert.Equal(t, "morpheus:1", first.Misc["LexicalDiscriminator"])
	// A lemma with no homograph number has a headword and no discriminator.
	for _, sentence := range document.Sentences {
		for _, word := range sentence.Words() {
			assert.NotEmpty(t, word.Misc["Headword"], word.Form)
			if _, ok := word.Misc["LexicalDiscriminator"]; ok {
				assert.True(t, strings.HasPrefix(word.Misc["LexicalDiscriminator"], "morpheus:"))
			}
		}
	}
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
	syntax, _ := document.Sentences[0].Comment("syntax")
	assert.Equal(t, "absent", syntax)
	for _, sentence := range document.Sentences {
		for _, line := range sentence.Lines {
			assert.Equal(t, -1, line.Head)
			assert.Equal(t, "_", line.DepRel)
			assert.Equal(t, "_", line.Deps)
		}
	}
}

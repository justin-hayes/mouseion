//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestClassicalPreparationStoresNativeAGDTSyntax is the acceptance seam for
// native syntax (A1): Add, the classical preparation worker, then the
// stored run, tokens and unprinted nodes.
func TestClassicalPreparationStoresNativeAGDTSyntax(t *testing.T) {
	t.Parallel()
	ctx, store, pool, h, _, client, _, fixture := preparationHarnessForSource(t, preparationSource{
		file: "oga-src-syntax.conllu", firstStart: "1.1.1", firstEnd: "1.1.3", firstWords: 11, secondStart: "2.1.1", secondEnd: "2.1.1", secondWords: 1,
		interpretation: ancientgreek.InterpretationVersionNativeAGDT,
	}, nil)
	learner := createAccount(t, ctx, store, "classical-native-syntax", "learner-password")
	cookies, csrf := loginCookies(t, h, learner.Username, "learner-password")

	addClassicalTestUnits(t, h, cookies, csrf, "synthetic-work-1", "synthetic-work-2")
	owned := booksByReadingUnit(t, store, learner.ID)
	firstID := owned[fixture.unitOneKey]
	require.NotEmpty(t, firstID)
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "classical preparation client", client.Stop)
	waitForPreparedBooks(t, pool, learner.ID, 2)

	var runID, state, version string
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT p.analysis_run_id::text, r.syntax_state, r.analyzer_version
		FROM book_current_analyses p JOIN analysis_runs r ON r.id = p.analysis_run_id
		WHERE p.owner_id=$1 AND p.book_id=$2`, learner.ID, firstID).Scan(&runID, &state, &version))

	t.Run("Sentence study shows Word relations read from the stored syntax", func(t *testing.T) {
		var corpusID, unitID string
		require.NoError(t, pool.QueryRow(ctx, `SELECT r.corpus_id::text, s.unit_id FROM analysis_runs r
			JOIN corpus_sentences s ON s.analysis_run_id=r.id WHERE r.owner_id=$1 AND r.id=$2 AND s.sentence_ordinal=0`,
			learner.ID, runID).Scan(&corpusID, &unitID))
		query := url.Values{
			"book": {firstID}, "run": {runID}, "corpus": {corpusID}, "unit": {unitID},
			"sentence": {"0"}, "target": {"1"},
		}
		response := perform(t, h, http.MethodGet, "/grc/corpus/concordance/sentence?"+query.Encode(), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		body := response.Body.String()
		assert.Contains(t, body, `<summary>Word relations</summary>`)
		assert.NotContains(t, body, "Syntax unavailable")
		assert.Contains(t, body, `<td>Κῦρος</td><td>subject</td><td>‹an unprinted word› (top of the sentence)</td>`)
		assert.Contains(t, body, `<strong>ἄνδρας<span class="sr-only"> (identified target)</span></strong></td><td>describes a noun</td><td>‹an unprinted word› (top of the sentence)</td>`, "a chain of unprinted heads ending at the root")
		assert.NotContains(t, body, `<td>;</td>`, "punctuation has no row")
		assert.Equal(t, 1, strings.Count(body, `id="sentence-study-unprinted-note"`))
	})

	t.Run("the run records native AGDT syntax under the new interpretation version", func(t *testing.T) {
		assert.Equal(t, "native_agdt", state)
		assert.True(t, strings.HasPrefix(version, ancientgreek.InterpretationVersionNativeAGDT), version)
	})

	t.Run("the run records the AGDT Native tag scheme and each token its postag", func(t *testing.T) {
		var scheme string
		require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(native_tag_scheme, '') FROM analysis_runs WHERE owner_id=$1 AND id=$2`, learner.ID, runID).Scan(&scheme))
		require.Equal(t, ancientgreek.NativeTagSchemeAGDT, scheme)

		rows, err := pool.Query(ctx, `SELECT surface, COALESCE(native_tag, '') FROM corpus_tokens
			WHERE analysis_run_id=$1 AND sentence_ordinal=0 ORDER BY token_ordinal`, runID)
		require.NoError(t, err)
		defer rows.Close()
		var tags []string
		for rows.Next() {
			var surface, tag string
			require.NoError(t, rows.Scan(&surface, &tag))
			tags = append(tags, surface+"="+tag)
		}
		require.NoError(t, rows.Err())
		require.Equal(t, []string{"Κῦρος=n-s---mn-", "ἄνδρας=n-p---ma-", ";=u--------"}, tags)
	})

	t.Run("Sentence study shows the AGDT postag with its tagset name", func(t *testing.T) {
		var corpusID, unitID string
		require.NoError(t, pool.QueryRow(ctx, `SELECT r.corpus_id::text, s.unit_id FROM analysis_runs r
			JOIN corpus_sentences s ON s.analysis_run_id=r.id WHERE r.owner_id=$1 AND r.id=$2 AND s.sentence_ordinal=0`,
			learner.ID, runID).Scan(&corpusID, &unitID))
		query := url.Values{
			"book": {firstID}, "run": {runID}, "corpus": {corpusID}, "unit": {unitID},
			"sentence": {"0"}, "target": {"1"},
		}
		response := perform(t, h, http.MethodGet, "/grc/corpus/concordance/sentence?"+query.Encode(), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		_, alternative, _ := strings.Cut(response.Body.String(), `id="sentence-study-text-alternative"`)
		require.Contains(t, alternative, `<code>PROPN</code><span class="metadata"> · n-s---mn- (AGDT)</span>`, "the AGDT postag and its tagset name sit beside UPOS")
	})

	t.Run("Native tags add no vocabulary identity", func(t *testing.T) {
		rows, err := pool.Query(ctx, `SELECT canonical_lemma, occurrence_count FROM vocabulary_browse_counts
			WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3`, learner.ID, firstID, runID)
		require.NoError(t, err)
		defer rows.Close()
		got := map[string]int64{}
		for rows.Next() {
			var lemma string
			var count int64
			require.NoError(t, rows.Scan(&lemma, &count))
			got[lemma] = count
		}
		require.NoError(t, rows.Err())
		assert.Equal(t, map[string]int64{"ἀνήρ": 1, "λέγω": 1, "λύω": 5, "παῖσ": 1}, got,
			"the imported Book's vocabulary identities are its lemmas, not its tags")
	})

	type storedToken struct {
		surface, dependency, node string
		head                      int
	}
	rows, err := pool.Query(ctx, `
		SELECT surface, dependency, head, COALESCE(head_unprinted_node, '')
		FROM corpus_tokens WHERE analysis_run_id=$1 AND sentence_ordinal=$2 ORDER BY token_ordinal`, runID, 0)
	require.NoError(t, err)
	var first []storedToken
	for rows.Next() {
		var token storedToken
		require.NoError(t, rows.Scan(&token.surface, &token.dependency, &token.head, &token.node))
		first = append(first, token)
	}
	require.NoError(t, rows.Err())
	rows.Close()

	t.Run("relations are verbatim and heads follow the decided encoding", func(t *testing.T) {
		assert.Equal(t, []storedToken{
			{surface: "Κῦρος", dependency: "SBJ", head: 0, node: "2"},
			{surface: "ἄνδρας", dependency: "ATR", head: 1, node: "3"},
			{surface: ";", dependency: "AuxK", head: 2, node: "2"},
		}, first)
	})

	t.Run("unprinted nodes keep their relation and head", func(t *testing.T) {
		type storedNode struct {
			id, dependency string
			headToken      *int64
			headNode       string
		}
		nodeRows, err := pool.Query(ctx, `
			SELECT source_id, dependency, head_token_ordinal, COALESCE(head_unprinted_node, '')
			FROM corpus_unprinted_syntax_nodes WHERE analysis_run_id=$1 AND sentence_ordinal=0 ORDER BY source_id`, runID)
		require.NoError(t, err)
		defer nodeRows.Close()
		var nodes []storedNode
		for nodeRows.Next() {
			var node storedNode
			require.NoError(t, nodeRows.Scan(&node.id, &node.dependency, &node.headToken, &node.headNode))
			nodes = append(nodes, node)
		}
		require.NoError(t, nodeRows.Err())
		assert.Equal(t, []storedNode{{"2", "PRED", nil, ""}, {"3", "OBJ", nil, "2"}}, nodes)
	})

	t.Run("a comma root is self-headed and the Zeta defect is repaired", func(t *testing.T) {
		var rootDependency string
		var rootHead int
		require.NoError(t, pool.QueryRow(ctx, `SELECT dependency, head FROM corpus_tokens WHERE analysis_run_id=$1 AND sentence_ordinal=1 AND token_ordinal=0`, runID).Scan(&rootDependency, &rootHead))
		assert.Equal(t, "AuxK", rootDependency)
		assert.Zero(t, rootHead)
		var aux string
		require.NoError(t, pool.QueryRow(ctx, `SELECT dependency FROM corpus_tokens WHERE analysis_run_id=$1 AND surface='καί'`, runID).Scan(&aux))
		assert.Equal(t, []byte("AuxZ"), []byte(aux), "the stored relation is the Latin-script AuxZ")
	})

	t.Run("morphology maps VerbForm, Aspect, the perfect and common gender", func(t *testing.T) {
		morphology := func(surface string) map[string]string {
			var raw map[string]string
			require.NoError(t, pool.QueryRow(ctx, `SELECT morphology FROM corpus_tokens WHERE analysis_run_id=$1 AND surface=$2`, runID, surface).Scan(&raw))
			return raw
		}
		assert.Equal(t, "Perf", morphology("λέλυκε")["Aspect"])
		assert.Equal(t, "Past", morphology("λέλυκε")["Tense"])
		assert.Equal(t, "Imp", morphology("ἔλυε")["Aspect"])
		assert.Equal(t, map[string]string{"Tense": "Pres", "VerbForm": "Inf", "Voice": "Act"}, morphology("λύειν"))
		assert.Equal(t, "Part", morphology("λύων")["VerbForm"])
		assert.Equal(t, "Fem,Masc", morphology("παῖς")["Gender"])
	})

	t.Run("Sentence study offers Word relations rather than Syntax unavailable", func(t *testing.T) {
		var syntaxState string
		require.NoError(t, pool.QueryRow(ctx, `SELECT syntax_state FROM analysis_runs WHERE id=$1`, runID).Scan(&syntaxState))
		assert.Equal(t, "native_agdt", syntaxState)
		assert.False(t, sentenceStudySyntaxUnavailable(domain.SentenceStudy{SyntaxState: syntaxState}))
	})
}

// legacyGreekWriter publishes the run an earlier interpretation version wrote,
// then passes requests through. A run before the Native tag carried no scheme
// and no token tag. Without nativeSyntax it also writes the hook before native
// syntax (oga-agdt-upos/5): the placeholder relation, every token its own head,
// no unprinted nodes and the earlier identity. With nativeSyntax it keeps the
// source's own syntax (oga-agdt-syntax/1).
type legacyGreekWriter struct {
	next   ancientgreek.ImportWriter
	legacy atomic.Bool
	// nativeSyntax keeps the native AGDT syntax; the zero value writes the
	// absent state oga-agdt-upos/5 used.
	nativeSyntax bool
}

func (w *legacyGreekWriter) WriteImportedAnalysis(ctx context.Context, request ancientgreek.ImportWriteRequest) (ancientgreek.ImportWriteResult, error) {
	if w.legacy.Load() {
		request.NativeTagScheme = ""
		if !w.nativeSyntax {
			request.SyntaxState = ancientgreek.SyntaxStateAbsent
			request.AnalyzerVersion = strings.Replace(request.AnalyzerVersion, "oga-agdt-feats/2", "oga-agdt-feats/1", 1)
			request.ConfigIdentity = ancientgreek.ImportConfigIdentity(request.Definition, ancientgreek.SyntaxStateAbsent)
		}
		sentences := make([]analyzer.Sentence, len(request.Result.Sentences))
		for i, sentence := range request.Result.Sentences {
			sentence.Tokens = append([]analyzer.Token(nil), sentence.Tokens...)
			for j := range sentence.Tokens {
				sentence.Tokens[j].NativeTag = ""
			}
			if !w.nativeSyntax {
				sentence.UnprintedNodes = nil
				for j := range sentence.Tokens {
					sentence.Tokens[j].Dependency, sentence.Tokens[j].Head, sentence.Tokens[j].HeadUnprintedNode = "dep", 0, ""
				}
			}
			sentences[i] = sentence
		}
		request.Result.Sentences = sentences
	}
	return w.next.WriteImportedAnalysis(ctx, request)
}

// legacySpacingWriter publishes the text an earlier interpretation version
// wrote: every printed token separated by one space (the /2 spacing), then
// passes requests through.
type legacySpacingWriter struct {
	next   ancientgreek.ImportWriter
	legacy atomic.Bool
}

func (w *legacySpacingWriter) WriteImportedAnalysis(ctx context.Context, request ancientgreek.ImportWriteRequest) (ancientgreek.ImportWriteResult, error) {
	if w.legacy.Load() {
		request.FullText, request.Result.Sentences = spaceEveryPrintedToken(request.Result.Sentences)
		request.SourceBytes = []byte(request.FullText)
	}
	return w.next.WriteImportedAnalysis(ctx, request)
}

// spaceEveryPrintedToken rebuilds each sentence from its printed tokens with
// the earlier version's single-space separator, and returns the unit text the
// request carries.
func spaceEveryPrintedToken(sentences []analyzer.Sentence) (string, []analyzer.Sentence) {
	out := make([]analyzer.Sentence, len(sentences))
	var fullText []rune
	for i, sentence := range sentences {
		rebuilt := sentence
		rebuilt.Tokens = append([]analyzer.Token(nil), sentence.Tokens...)
		var text []rune
		for j := range rebuilt.Tokens {
			if j > 0 {
				text = append(text, ' ')
			}
			start := len(text)
			text = append(text, []rune(rebuilt.Tokens[j].Surface)...)
			rebuilt.Tokens[j].Location.StartOffset = uint64(start)
			rebuilt.Tokens[j].Location.EndOffset = uint64(len(text))
		}
		if len(fullText) > 0 {
			fullText = append(fullText, '\n')
		}
		sentenceStart := len(fullText)
		fullText = append(fullText, text...)
		rebuilt.Text = string(text)
		rebuilt.Location.StartOffset = uint64(sentenceStart)
		rebuilt.Location.EndOffset = uint64(len(fullText))
		for j := range rebuilt.Tokens {
			rebuilt.Tokens[j].Location.StartOffset += uint64(sentenceStart)
			rebuilt.Tokens[j].Location.EndOffset += uint64(sentenceStart)
		}
		out[i] = rebuilt
	}
	return string(fullText), out
}

// TestClassicalBookPreparedBeforeNativeSyntaxIsOfferedTheNewAnalysis proves the
// migration path from a real old run: a Book prepared under oga-agdt-upos/5
// (syntax absent) with a correction and an exclusion is offered "A newer
// analysis is available" once the catalog's interpretation version moves to
// oga-agdt-syntax/3; confirming publishes a native_agdt run and carries both
// decisions onto its identical tokens.
func TestClassicalBookPreparedBeforeNativeSyntaxIsOfferedTheNewAnalysis(t *testing.T) {
	t.Parallel()
	legacy := &legacyGreekWriter{}
	legacy.legacy.Store(true)
	ctx, store, pool, h, service, client, _, fixture := preparationHarnessForSource(t, preparationSource{
		file: "oga-src-book1.conllu", firstStart: "1.1.1", firstEnd: "1.1.2", firstWords: 4, secondStart: "2.1.1", secondEnd: "2.1.1", secondWords: 2,
		wrapWriter: func(next ancientgreek.ImportWriter) ancientgreek.ImportWriter { legacy.next = next; return legacy },
	}, nil)
	learner := createAccount(t, ctx, store, "native-syntax-update", "learner-password")
	cookies, csrf := loginCookies(t, h, learner.Username, "learner-password")
	addClassicalTestUnits(t, h, cookies, csrf, "synthetic-work-1", "synthetic-work-2")
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "native syntax update client", client.Stop)
	waitForPreparedBooks(t, pool, learner.ID, 2)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, learner.ID, classical.Language))
	h.services.AnalysisUpdates = service
	legacy.legacy.Store(false)

	owned := booksByReadingUnit(t, store, learner.ID)
	firstID, secondID := owned[fixture.unitOneKey], owned[fixture.unitTwoKey]
	require.NotEmpty(t, firstID)
	require.NotEmpty(t, secondID)
	oldRun := preparedRunID(t, pool, learner.ID, firstID)

	var oldState, oldVersion string
	require.NoError(t, pool.QueryRow(ctx, `SELECT syntax_state, analyzer_version FROM analysis_runs WHERE id=$1`, oldRun).Scan(&oldState, &oldVersion))
	assert.Equal(t, "absent", oldState)
	assert.True(t, strings.HasPrefix(oldVersion, "oga-agdt-upos/5"), oldVersion)
	assert.Equal(t, 0, countRows(t, pool, `SELECT count(*) FROM corpus_unprinted_syntax_nodes WHERE analysis_run_id=$1`, oldRun))
	assert.Equal(t, 0, countRows(t, pool, `SELECT count(*) FROM corpus_tokens WHERE analysis_run_id=$1 AND dependency <> 'dep'`, oldRun))
	assert.NotContains(t, readingGet(t, h, "/reading", cookies), "A newer analysis is available", "a prepared Book starts current")

	// A correction on the first token and an exclusion on the second, both real.
	var corpusID, documentID string
	var starts, ends [2]int
	require.NoError(t, pool.QueryRow(ctx, `SELECT r.corpus_id::text, s.unit_id FROM analysis_runs r
		JOIN corpus_sentences s ON s.owner_id=r.owner_id AND s.analysis_run_id=r.id
		WHERE r.owner_id=$1 AND r.id=$2 AND s.sentence_ordinal=0`, learner.ID, oldRun).Scan(&corpusID, &documentID))
	for ordinal := range 2 {
		require.NoError(t, pool.QueryRow(ctx, `SELECT start_offset, end_offset FROM corpus_tokens
			WHERE analysis_run_id=$1 AND sentence_ordinal=0 AND token_ordinal=$2`, oldRun, ordinal).Scan(&starts[ordinal], &ends[ordinal]))
	}
	_, err := pool.Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		VALUES($1,$2,$3,$4,$5,$6,$7,'ἄγω','ancient-greek','1',false)`, learner.ID, firstID, corpusID, oldRun, documentID, starts[0], ends[0])
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,excluded)
		VALUES($1,$2,$3,$4,$5,$6,$7,true)`, learner.ID, firstID, corpusID, oldRun, documentID, starts[1], ends[1])
	require.NoError(t, err)

	bumpInterpretation(t, pool, ancientgreek.InterpretationVersionNativeAGDT, fixture.unitOneKey, fixture.unitTwoKey)
	assert.Contains(t, readingGet(t, h, "/reading", cookies), "A newer analysis is available", "every Greek Book is offered the new version")

	harness := workUpdateHarness{
		ctx: ctx, store: store, pool: pool, h: h, updates: service,
		learnerID: learner.ID, cookies: cookies, csrf: csrf, fixture: fixture,
		firstID: firstID, secondID: secondID,
	}
	for _, id := range []string{firstID, secondID} {
		submitted := submitBookAnalysisUpdate(t, harness, harness.book(t, id))
		require.Equal(t, http.StatusSeeOther, submitted.Code, submitted.Body.String())
	}

	require.Eventually(t, func() bool {
		var count int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM classical_prepared_definitions
			WHERE owner_id=$1 AND interpretation_version=$2`, learner.ID, ancientgreek.InterpretationVersionNativeAGDT).Scan(&count); err != nil {
			return false
		}
		return count == 2
	}, 60*time.Second, 50*time.Millisecond, "both updates publish the new interpretation")

	newRun := preparedRunID(t, pool, learner.ID, firstID)
	assert.NotEqual(t, oldRun, newRun)
	var published, state, version string
	require.NoError(t, pool.QueryRow(ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, learner.ID, firstID).Scan(&published))
	assert.Equal(t, newRun, published, "the update publishes the new analysis")
	require.NoError(t, pool.QueryRow(ctx, `SELECT syntax_state, analyzer_version FROM analysis_runs WHERE id=$1`, newRun).Scan(&state, &version))
	assert.Equal(t, "native_agdt", state)
	assert.True(t, strings.HasPrefix(version, ancientgreek.InterpretationVersionNativeAGDT), version)
	assert.Positive(t, countRows(t, pool, `SELECT count(*) FROM corpus_unprinted_syntax_nodes WHERE analysis_run_id=$1`, newRun), "the new run stores the unprinted nodes")

	t.Run("the correction and the exclusion carry onto the identical tokens", func(t *testing.T) {
		assert.Equal(t, 1, countRows(t, pool, `SELECT count(*) FROM occurrence_lemma_corrections WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 AND NOT excluded AND canonical_lemma='ἄγω' AND start_offset=$4`, learner.ID, firstID, newRun, starts[0]))
		assert.Equal(t, 1, countRows(t, pool, `SELECT count(*) FROM occurrence_lemma_corrections WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 AND excluded AND start_offset=$4`, learner.ID, firstID, newRun, starts[1]))
		assert.Equal(t, 1, countRows(t, pool, `SELECT count(*) FROM analysis_decision_carry_overs WHERE owner_id=$1 AND analysis_run_id=$2 AND carried=2 AND total=2`, learner.ID, newRun))
		assert.Equal(t, 2, countRows(t, pool, `SELECT count(*) FROM occurrence_lemma_corrections WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3`, learner.ID, firstID, oldRun), "the earlier decisions stay frozen on the old run")
	})
	t.Run("the offer clears once the new analysis is published", func(t *testing.T) {
		assert.NotContains(t, readingGet(t, h, "/reading", cookies), "A newer analysis is available")
	})
}

// TestClassicalBookPreparedBeforeNativeTagsIsOfferedTheNewAnalysis proves the
// migration path from a real oga-agdt-syntax/1 run: a Book prepared under that
// version keeps the source's syntax but records no Native tag scheme and no
// token tag, and once the catalog moves to oga-agdt-syntax/3 it is offered "A
// newer analysis is available" like any other version raise.
func TestClassicalBookPreparedBeforeNativeTagsIsOfferedTheNewAnalysis(t *testing.T) {
	t.Parallel()
	legacy := &legacyGreekWriter{nativeSyntax: true}
	legacy.legacy.Store(true)
	ctx, store, pool, h, service, client, _, fixture := preparationHarnessForSource(t, preparationSource{
		file: "oga-src-book1.conllu", firstStart: "1.1.1", firstEnd: "1.1.2", firstWords: 4, secondStart: "2.1.1", secondEnd: "2.1.1", secondWords: 2,
		interpretation: "oga-agdt-syntax/1",
		wrapWriter:     func(next ancientgreek.ImportWriter) ancientgreek.ImportWriter { legacy.next = next; return legacy },
	}, nil)
	learner := createAccount(t, ctx, store, "native-tag-update", "learner-password")
	cookies, csrf := loginCookies(t, h, learner.Username, "learner-password")
	addClassicalTestUnits(t, h, cookies, csrf, "synthetic-work-1", "synthetic-work-2")
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "native tag update client", client.Stop)
	waitForPreparedBooks(t, pool, learner.ID, 2)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, learner.ID, classical.Language))
	h.services.AnalysisUpdates = service
	legacy.legacy.Store(false)

	owned := booksByReadingUnit(t, store, learner.ID)
	firstID, secondID := owned[fixture.unitOneKey], owned[fixture.unitTwoKey]
	require.NotEmpty(t, firstID)
	require.NotEmpty(t, secondID)
	oldRun := preparedRunID(t, pool, learner.ID, firstID)

	var oldVersion, oldScheme string
	require.NoError(t, pool.QueryRow(ctx, `SELECT analyzer_version, COALESCE(native_tag_scheme, '') FROM analysis_runs WHERE id=$1`, oldRun).Scan(&oldVersion, &oldScheme))
	require.True(t, strings.HasPrefix(oldVersion, "oga-agdt-syntax/1+"), oldVersion)
	require.Empty(t, oldScheme, "a run before the Native tag records no scheme")
	require.Zero(t, countRows(t, pool, `SELECT count(*) FROM corpus_tokens WHERE analysis_run_id=$1 AND native_tag IS NOT NULL`, oldRun), "a run before the Native tag stores no token tag")
	require.Positive(t, countRows(t, pool, `SELECT count(*) FROM corpus_unprinted_syntax_nodes WHERE analysis_run_id=$1`, oldRun), "the earlier version kept the source's syntax")
	require.NotContains(t, readingGet(t, h, "/reading", cookies), "A newer analysis is available", "a prepared Book starts current")

	bumpInterpretation(t, pool, ancientgreek.InterpretationVersionNativeAGDT, fixture.unitOneKey, fixture.unitTwoKey)

	harness := workUpdateHarness{
		ctx: ctx, store: store, pool: pool, h: h, updates: service,
		learnerID: learner.ID, cookies: cookies, csrf: csrf, fixture: fixture,
		firstID: firstID, secondID: secondID,
	}
	require.Contains(t, readingGet(t, h, "/reading", cookies), "A newer analysis is available", "every Greek Book is offered the new version")
	for _, id := range []string{firstID, secondID} {
		book := harness.book(t, id)
		candidate, ok := analysisUpdateCandidatesFor(t, harness, book)[book.Acquired.Source.ID]
		require.True(t, ok, "the Book has an offer")
		require.Equal(t, ancientgreek.InterpretationVersionNativeAGDT, candidate.Target.AnalyzerVersion)
		require.Equal(t, preparedRunID(t, pool, learner.ID, id), candidate.PublishedRunID)
	}
}

// TestClassicalBookPreparedBeforeTheSpacingCorrectionIsOfferedTheNewAnalysis
// proves the migration path from an oga-agdt-syntax/2 run: legacySpacingWriter
// reproduces the text that version wrote, and once the catalog moves to
// oga-agdt-syntax/3 the Book is offered "A newer analysis is available" with
// the new change note; confirming publishes the corrected unit text in a new
// run and a new content revision.
func TestClassicalBookPreparedBeforeTheSpacingCorrectionIsOfferedTheNewAnalysis(t *testing.T) {
	t.Parallel()
	legacy := &legacySpacingWriter{}
	legacy.legacy.Store(true)
	ctx, store, pool, h, service, client, _, fixture := preparationHarnessForSource(t, preparationSource{
		file: "oga-src-spacing.conllu", firstStart: "1.1.1", firstEnd: "1.1.1", firstWords: 3, secondStart: "2.1.1", secondEnd: "2.1.1", secondWords: 2,
		interpretation: "oga-agdt-syntax/2",
		wrapWriter:     func(next ancientgreek.ImportWriter) ancientgreek.ImportWriter { legacy.next = next; return legacy },
	}, nil)
	learner := createAccount(t, ctx, store, "spacing-update", "learner-password")
	cookies, csrf := loginCookies(t, h, learner.Username, "learner-password")
	addClassicalTestUnits(t, h, cookies, csrf, "synthetic-work-1", "synthetic-work-2")
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "spacing update client", client.Stop)
	waitForPreparedBooks(t, pool, learner.ID, 2)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, learner.ID, classical.Language))
	h.services.AnalysisUpdates = service
	legacy.legacy.Store(false)

	owned := booksByReadingUnit(t, store, learner.ID)
	firstID, secondID := owned[fixture.unitOneKey], owned[fixture.unitTwoKey]
	require.NotEmpty(t, firstID)
	require.NotEmpty(t, secondID)
	oldRun := preparedRunID(t, pool, learner.ID, firstID)
	var oldText, oldRevision string
	require.NoError(t, pool.QueryRow(ctx, `SELECT sentence_text FROM corpus_sentences WHERE analysis_run_id=$1 AND sentence_ordinal=0`, oldRun).Scan(&oldText))
	require.Equal(t, "( ἀλλ ’ ἔφη ) ‘ λόγος ’", oldText, "the old run holds the previous spacing")
	require.NoError(t, pool.QueryRow(ctx, `SELECT current_content_revision_id::text FROM source_materials WHERE owner_id=$1 AND book_id=$2`, learner.ID, firstID).Scan(&oldRevision))
	require.NotContains(t, readingGet(t, h, "/reading", cookies), analysisUpdateNotice, "a prepared Book starts current")

	bumpInterpretation(t, pool, ancientgreek.InterpretationVersionNativeAGDT, fixture.unitOneKey, fixture.unitTwoKey)
	offer := readingGet(t, h, "/reading", cookies)
	require.Contains(t, offer, analysisUpdateNotice)
	require.Contains(t, offer, "Corrects the spacing of the text.", "the offer shows the /3 change note")

	harness := workUpdateHarness{
		ctx: ctx, store: store, pool: pool, h: h, updates: service,
		learnerID: learner.ID, cookies: cookies, csrf: csrf, fixture: fixture,
		firstID: firstID, secondID: secondID,
	}
	for _, id := range []string{firstID, secondID} {
		submitted := submitBookAnalysisUpdate(t, harness, harness.book(t, id))
		require.Equal(t, http.StatusSeeOther, submitted.Code, submitted.Body.String())
	}

	require.Eventually(t, func() bool {
		var count int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM classical_prepared_definitions
			WHERE owner_id=$1 AND interpretation_version=$2`, learner.ID, ancientgreek.InterpretationVersionNativeAGDT).Scan(&count); err != nil {
			return false
		}
		return count == 2
	}, 60*time.Second, 50*time.Millisecond, "both updates publish the new interpretation")

	t.Run("the update publishes a new analysis run", func(t *testing.T) {
		newRun := preparedRunID(t, pool, learner.ID, firstID)
		require.NotEqual(t, oldRun, newRun)
		var published string
		require.NoError(t, pool.QueryRow(ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, learner.ID, firstID).Scan(&published))
		require.Equal(t, newRun, published, "the update publishes the new analysis")
	})
	t.Run("the corrected text is a new content revision", func(t *testing.T) {
		newRun := preparedRunID(t, pool, learner.ID, firstID)
		var newText, newRevision string
		require.NoError(t, pool.QueryRow(ctx, `SELECT sentence_text FROM corpus_sentences WHERE analysis_run_id=$1 AND sentence_ordinal=0`, newRun).Scan(&newText))
		require.Equal(t, "(ἀλλ’ ἔφη) ‘λόγος’", newText, "the new revision carries the corrected text")
		require.NoError(t, pool.QueryRow(ctx, `SELECT current_content_revision_id::text FROM source_materials WHERE owner_id=$1 AND book_id=$2`, learner.ID, firstID).Scan(&newRevision))
		require.NotEqual(t, oldRevision, newRevision, "the corrected text is a new content revision")
	})
}

//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSentenceStudyShowsACorrectedGreekLemmaAsACitationForm holds that a
// corrected Greek lemma never reaches Sentence study as its folded key. A
// correction stores only the key, so Sentence study shows the headword of any of
// the owner's words that share it, and otherwise the key with its word-final
// sigma unfolded.
func TestSentenceStudyShowsACorrectedGreekLemmaAsACitationForm(t *testing.T) {
	t.Parallel()
	ctx, store, pool, h := ancientGreekHarness(t)
	learner := createAccount(t, ctx, store, "greek-corrected-study", "learner-password")
	registration, err := registerGreekDefinition(t, ctx, store, learner.ID, greekTestDefinition())
	require.NoError(t, err)
	importGreekFixture(t, ctx, store, learner.ID, registration.BookID, "oga-src-browse.conllu")

	cookies, _ := loginCookies(t, h, learner.Username, "learner-password")
	require.NoError(t, store.SetActiveStudyLanguage(ctx, learner.ID, "grc"))

	occurrences, err := store.ListLemmaReviewOccurrences(ctx, learner.ID, registration.BookID, "δέω")
	require.NoError(t, err)
	require.Len(t, occurrences, 2)
	// λόγος folds to the key λόγοσ, which the Book's λόγος tokens carry with
	// their headword. φίλος folds to φίλοσ, which no word of the owner carries.
	confirmLemmaDecision(t, h, learner.ID, registration.BookID, "correct", "λόγος", occurrences[0].ID())
	confirmLemmaDecision(t, h, learner.ID, registration.BookID, "correct", "φίλος", occurrences[1].ID())

	var run, corpus string
	require.NoError(t, pool.QueryRow(ctx, `SELECT analysis_run_id::text, corpus_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, learner.ID, registration.BookID).Scan(&run, &corpus))
	unit := domain.ClassicalUnitID(greekTestDefinition().Key)
	studyOf := func(t *testing.T, sentence, target int64) string {
		t.Helper()
		query := url.Values{
			"book": {registration.BookID}, "run": {run}, "corpus": {corpus}, "unit": {unit},
			"sentence": {strconv.FormatInt(sentence, 10)}, "target": {strconv.FormatInt(target, 10)},
		}
		response := perform(t, h, http.MethodGet, "/grc/corpus/concordance/sentence?"+query.Encode(), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code, "body=%s", response.Body.String())
		return response.Body.String()
	}

	// Each assertion reads the corrected δέω token's own evidence line, named
	// by its analyzer lemma, so another word's headword cannot satisfy it.
	t.Run("a stored citation form is shown for the corrected key", func(t *testing.T) {
		body := studyOf(t, 0, 1)
		require.Contains(t, body, "analyzer lemma <code>δέω1</code>, citation headword <code>λόγος</code>; morphology")
		require.NotContains(t, body, "λόγοσ")
	})

	t.Run("a key with no stored citation form has its final sigma unfolded", func(t *testing.T) {
		body := studyOf(t, 1, 1)
		require.Contains(t, body, "analyzer lemma <code>δέω2</code>, effective lemma <code>φίλος</code>; morphology")
		require.NotContains(t, body, "φίλοσ")
	})
}

// TestSentenceStudyShowsAModernGreekKeyWithNoCitationFormUnfolded holds the same
// rule for Modern Greek: an analysed key with no stored citation form reaches
// Sentence study with its word-final sigma unfolded, never as the folded key.
func TestSentenceStudyShowsAModernGreekKeyWithNoCitationFormUnfolded(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	const text = "logos filos."
	fixture := analyzeBook(t, s, "modern-greek-corrected-study", "el", "Modern Greek", text, func(unitID string, req analyzer.AnalyzeRequest) analyzer.Result {
		at := func(start, end uint64) analyzer.SourceLocation {
			return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
		}
		word := func(surface, raw, lemma string, upos domain.UPOS, dependency string, start, end uint64) analyzer.Token {
			return analyzer.Token{Surface: surface, RawLemma: raw, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Location: at(start, end)}
		}
		return analyzer.Result{
			SchemaVersion: "1.2.0", Language: req.Language,
			Sentences: []analyzer.Sentence{{
				Text: text, Location: at(0, uint64(len([]rune(text)))),
				Tokens: []analyzer.Token{
					word("logos", "λόγοσ", "λόγοσ", "NOUN", "root", 0, 5),
					word("filos", "φίλω", "φίλοσ", "ADJ", "amod", 6, 11),
					word(".", ".", ".", "PUNCT", "punct", 11, 12),
				},
			}},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "modern-greek", Version: "1"},
		}
	})
	// A correction stores only the key, so the display has no citation form to
	// prefer and must unfold the key itself.
	_, err := s.store.Pool().Exec(t.Context(), `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version)
		VALUES($1,$2,$3,$4,$5,6,11,'φίλοσ','modern-greek','1')`,
		s.alice.ID, fixture.book.ID, fixture.corpusID, fixture.runID, fixture.unitID)
	require.NoError(t, err)

	query := url.Values{"book": {fixture.book.ID}, "run": {fixture.runID}, "corpus": {fixture.corpusID}, "unit": {fixture.unitID}, "sentence": {"0"}, "target": {"1"}}
	response := getAs(t, s.h, "/el/corpus/concordance/sentence?"+query.Encode(), s.aliceCookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	body := response.Body.String()
	assert.Contains(t, body, "effective lemma <code>φίλος</code>")
	assert.NotContains(t, body, "φίλοσ")
}

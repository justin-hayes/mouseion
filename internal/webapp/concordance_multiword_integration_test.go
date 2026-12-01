//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestConcordanceMatchesAMultiwordTokensWrittenForm reads an analysis of "Er
// geht zum Haus." in which zum is expanded to zu + dem. The words share the
// written token's span (words 2 and 3 of the sentence).
func TestConcordanceMatchesAMultiwordTokensWrittenForm(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	ctx := t.Context()
	pool := s.store.Pool()
	runID := analyzeZumBook(t, s, "multiword-concordance", zumMultiword).runID

	search := func(t *testing.T, values url.Values) string {
		t.Helper()
		response := getAs(t, s.h, "/de/corpus/concordance?"+values.Encode(), s.aliceCookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		return response.Body.String()
	}
	results := func(body string) string {
		_, after, _ := strings.Cut(body, `<section id="concordance-results"`)
		return after
	}
	highlights := func(body string) []string {
		var found []string
		for _, part := range strings.Split(results(body), `<strong class="concordance-observed-target">`)[1:] {
			surface, _, _ := strings.Cut(part, "<")
			found = append(found, surface)
		}
		return found
	}

	t.Run("a surface query for the written form highlights it", func(t *testing.T) {
		body := search(t, url.Values{"term": {"zum"}})
		assert.Equal(t, []string{"zum"}, highlights(body))
		assert.Equal(t, 1, strings.Count(results(body), `class="concordance-row"`))
	})

	t.Run("a surface query for a word inside the token does not match it", func(t *testing.T) {
		assert.Empty(t, highlights(search(t, url.Values{"term": {"dem"}, "as": {"form"}})))
		assert.Empty(t, highlights(search(t, url.Values{"term": {"zu"}, "as": {"form"}})))
	})

	t.Run("a lemma query finds the word inside the written form once", func(t *testing.T) {
		body := search(t, url.Values{"term": {"zu"}, "as": {"lemma"}})
		assert.Equal(t, []string{"zum"}, highlights(body))
		assert.Equal(t, 1, strings.Count(results(body), `class="concordance-row"`))
	})

	t.Run("the Study link of a lemma query row names the written form", func(t *testing.T) {
		body := search(t, url.Values{"term": {"zu"}, "as": {"lemma"}})
		_, after, _ := strings.Cut(results(body), `class="concordance-study-link"`)
		_, href, _ := strings.Cut(after, `href="`)
		href, _, _ = strings.Cut(href, `"`)
		link, err := url.Parse(strings.ReplaceAll(href, "&amp;", "&"))
		require.NoError(t, err)
		assert.Equal(t, "zum", link.Query().Get("target_surface"))
	})

	t.Run("a query matching two words of one token returns one row", func(t *testing.T) {
		_, err := pool.Exec(ctx, `UPDATE corpus_tokens SET canonical_lemma='zu' WHERE analysis_run_id=$1 AND surface='dem'`, runID)
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := pool.Exec(ctx, `UPDATE corpus_tokens SET canonical_lemma='der' WHERE analysis_run_id=$1 AND surface='dem'`, runID)
			require.NoError(t, err)
		})
		body := search(t, url.Values{"term": {"zu"}, "as": {"lemma"}})
		assert.Equal(t, []string{"zum"}, highlights(body))
		assert.Equal(t, 1, strings.Count(results(body), `class="concordance-row"`))
	})

	t.Run("a lemma correction on the written token's span applies to its first word", func(t *testing.T) {
		// The words share the span, so the correction applies to the span's
		// first word, zu (ADR 0150).
		_, err := pool.Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
			SELECT t.owner_id, cai.book_id, t.corpus_id, t.analysis_run_id, s.unit_id, t.start_offset, t.end_offset, 'bei', 'de', '1', false
			  FROM corpus_tokens t
			  JOIN corpus_sentences s ON s.analysis_run_id=t.analysis_run_id AND s.sentence_ordinal=t.sentence_ordinal
			  JOIN current_analysis_identity cai ON cai.analysis_run_id=t.analysis_run_id
			 WHERE t.analysis_run_id=$1 AND t.surface='zu'`, runID)
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := pool.Exec(ctx, `DELETE FROM occurrence_lemma_corrections WHERE analysis_run_id=$1`, runID)
			require.NoError(t, err)
		})
		assert.Equal(t, []string{"zum"}, highlights(search(t, url.Values{"term": {"bei"}, "as": {"lemma"}})))
		assert.Empty(t, highlights(search(t, url.Values{"term": {"zu"}, "as": {"lemma"}})))
	})

	t.Run("an Occurrence exclusion applies to the first word only", func(t *testing.T) {
		// The exclusion applies to zu, the span's first word (ADR 0150). The
		// written-form row starts at zu, so it is excluded with it; dem keeps
		// its lemma row.
		_, err := pool.Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
			SELECT t.owner_id, cai.book_id, t.corpus_id, t.analysis_run_id, s.unit_id, t.start_offset, t.end_offset, NULL, NULL, NULL, true
			  FROM corpus_tokens t
			  JOIN corpus_sentences s ON s.analysis_run_id=t.analysis_run_id AND s.sentence_ordinal=t.sentence_ordinal
			  JOIN current_analysis_identity cai ON cai.analysis_run_id=t.analysis_run_id
			 WHERE t.analysis_run_id=$1 AND t.surface='zu'`, runID)
		require.NoError(t, err)
		assert.Empty(t, highlights(search(t, url.Values{"term": {"zum"}})))
		assert.Empty(t, highlights(search(t, url.Values{"term": {"zu"}, "as": {"lemma"}})))
		assert.Equal(t, []string{"zum"}, highlights(search(t, url.Values{"term": {"der"}, "as": {"lemma"}})))
	})
}

// concordanceForms searches the Concordance for a written form and returns the
// highlighted surface of each result.
func concordanceForms(t *testing.T, s *lookupsSetup, term string) []string {
	t.Helper()
	response := getAs(t, s.h, "/de/corpus/concordance?"+url.Values{"term": {term}, "as": {"form"}}.Encode(), s.aliceCookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	_, after, _ := strings.Cut(response.Body.String(), `<section id="concordance-results"`)
	var found []string
	for _, part := range strings.Split(after, `<strong class="concordance-observed-target">`)[1:] {
		surface, _, _ := strings.Cut(part, "<")
		found = append(found, surface)
	}
	return found
}

// TestConcordanceSurfaceQueryDoesNotMatchAWordInsideAMultiwordToken searches
// the forms of "Er geht zum Haus." analysed with zum as zu + dem.
func TestConcordanceSurfaceQueryDoesNotMatchAWordInsideAMultiwordToken(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	analyzeZumBook(t, s, "multiword-surface", zumMultiword)
	assert.Empty(t, concordanceForms(t, s, "dem"))
	assert.Empty(t, concordanceForms(t, s, "zu"))
	assert.Equal(t, []string{"zum"}, concordanceForms(t, s, "zum"))
}

// TestConcordanceSurfaceQueryMatchesZuDemWrittenOut searches the forms of "Er
// geht zu dem Haus." analysed with zu and dem as words of their own.
func TestConcordanceSurfaceQueryMatchesZuDemWrittenOut(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	analyzeZumBook(t, s, "multiword-written-out", zumWrittenOut)
	assert.Equal(t, []string{"dem"}, concordanceForms(t, s, "dem"))
	assert.Equal(t, []string{"zu"}, concordanceForms(t, s, "zu"))
	assert.Empty(t, concordanceForms(t, s, "zum"))
}

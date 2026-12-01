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

// TestConcordanceMatchesAMultiwordTokensWrittenForm reads a stored analysis of
// "Er geht zum Haus." in which zum is expanded to zu + dem. The words share the
// written token's span (tokens 2 and 3 of the sentence).
func TestConcordanceMatchesAMultiwordTokensWrittenForm(t *testing.T) {
	s := newLookupsSetup(t)
	ctx := t.Context()
	_, _, runID := seedTextBook(t, ctx, s.store, s.alice.ID, "multiword-concordance", "Er geht zum Haus.")
	pool := s.store.Pool()
	require.NoError(t, s.store.SetActiveStudyLanguage(ctx, s.alice.ID, "de"))

	_, err := pool.Exec(ctx, `UPDATE corpus_tokens SET token_ordinal=4 WHERE analysis_run_id=$1 AND sentence_ordinal=0 AND surface='Haus'`, runID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE corpus_tokens SET surface='zu', raw_lemma='zu', canonical_lemma='zu', upos='ADP' WHERE analysis_run_id=$1 AND sentence_ordinal=0 AND surface='zum'`, runID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset)
		SELECT owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,3,'dem','der','der','DET',dependency,head,'{}',start_offset,end_offset
		  FROM corpus_tokens WHERE analysis_run_id=$1 AND sentence_ordinal=0 AND surface='zu'`, runID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO corpus_multiword_tokens(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,written_form,start_offset,end_offset)
		SELECT owner_id,analysis_run_id,corpus_id,sentence_ordinal,2,3,'zum',start_offset,end_offset
		  FROM corpus_tokens WHERE analysis_run_id=$1 AND sentence_ordinal=0 AND surface='zu'`, runID)
	require.NoError(t, err)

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

	t.Run("a lemma query finds the word inside the written form once", func(t *testing.T) {
		body := search(t, url.Values{"term": {"zu"}, "as": {"lemma"}})
		assert.Equal(t, []string{"zum"}, highlights(body))
		assert.Equal(t, 1, strings.Count(results(body), `class="concordance-row"`))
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

	t.Run("a lemma correction on the written token's span still applies", func(t *testing.T) {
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

	t.Run("an Occurrence exclusion still applies", func(t *testing.T) {
		_, err := pool.Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
			SELECT t.owner_id, cai.book_id, t.corpus_id, t.analysis_run_id, s.unit_id, t.start_offset, t.end_offset, NULL, NULL, NULL, true
			  FROM corpus_tokens t
			  JOIN corpus_sentences s ON s.analysis_run_id=t.analysis_run_id AND s.sentence_ordinal=t.sentence_ordinal
			  JOIN current_analysis_identity cai ON cai.analysis_run_id=t.analysis_run_id
			 WHERE t.analysis_run_id=$1 AND t.surface='zu'`, runID)
		require.NoError(t, err)
		assert.Empty(t, highlights(search(t, url.Values{"term": {"zum"}})))
		assert.Empty(t, highlights(search(t, url.Values{"term": {"zu"}, "as": {"lemma"}})))
	})
}

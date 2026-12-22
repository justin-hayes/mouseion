//go:build integration

package webapp

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCorpusOpensOnVocabulary holds ADR 0208 §1's address rules: the Corpus
// base address redirects 303 to Concordance keeping its query when the query
// names a term (even an empty one), otherwise to Vocabulary without a query;
// the retired Vocabulary base addresses go straight to the same final address
// in one hop, and the other retired Vocabulary addresses keep their old
// successors.
func TestCorpusOpensOnVocabulary(t *testing.T) {
	t.Parallel()
	h, cookies, _, _, _, _ := languageContextHandler(t)

	t.Run("the Corpus base address redirects to its current view", func(t *testing.T) {
		for _, tc := range []struct{ from, to string }{
			{"/de/corpus", "/de/corpus/vocabulary"},
			{"/de/corpus?q=haus&as=lemma", "/de/corpus/vocabulary"},
			{"/de/corpus?term=gehen", "/de/corpus/concordance?term=gehen"},
			{"/de/corpus?term=&as=lemma", "/de/corpus/concordance?term=&as=lemma"},
			{"/de/corpus?term=gehen&term=also", "/de/corpus/concordance?term=gehen&term=also"},
			{"/corpus", "/de/corpus"},
			{"/corpus?term=gehen", "/de/corpus?term=gehen"},
		} {
			response := getAs(t, h, tc.from, cookies)
			assert.Equal(t, http.StatusSeeOther, response.Code, tc.from)
			assert.Equal(t, tc.to, response.Header().Get("Location"), tc.from)
		}
	})

	t.Run("the prefixed retired Vocabulary address goes straight to the final address", func(t *testing.T) {
		for _, tc := range []struct{ from, to string }{
			{"/de/vocabulary", "/de/corpus/vocabulary"},
			{"/de/vocabulary?q=haus", "/de/corpus/vocabulary"},
			{"/de/vocabulary?term=gehen", "/de/corpus/concordance?term=gehen"},
			{"/de/vocabulary?term=", "/de/corpus/concordance?term="},
			{"/de/vocabulary?term=gehen&as=lemma", "/de/corpus/concordance?term=gehen&as=lemma"},
			{"/it/vocabulary", "/it/corpus/vocabulary"},
			{"/it/vocabulary?term=andare&as=lemma", "/it/corpus/concordance?term=andare&as=lemma"},
			{"/it/vocabulary/concordance?term=andare", "/it/corpus/concordance?term=andare"},
			{"/it/vocabulary/concordance/sentence?sentence=0", "/it/corpus/concordance/sentence?sentence=0"},
			{"/fr/vocabulary", "/de/corpus/vocabulary"},
			{"/fr/vocabulary?term=gehen", "/de/corpus/concordance?term=gehen"},
		} {
			response := getAs(t, h, tc.from, cookies)
			assert.Equal(t, http.StatusSeeOther, response.Code, tc.from)
			assert.Equal(t, tc.to, response.Header().Get("Location"), tc.from)
		}
	})

	t.Run("the unprefixed retired Vocabulary address goes straight to the final address", func(t *testing.T) {
		for _, tc := range []struct{ from, to string }{
			{"/vocabulary", "/de/corpus/vocabulary"},
			{"/vocabulary?q=haus", "/de/corpus/vocabulary"},
			{"/vocabulary?term=gehen", "/de/corpus/concordance?term=gehen"},
			{"/vocabulary?term=", "/de/corpus/concordance?term="},
			{"/vocabulary?term=gehen&as=lemma", "/de/corpus/concordance?as=lemma&term=gehen"},
			{"/vocabulary?language=it&term=andare", "/it/corpus/concordance?term=andare"},
			{"/vocabulary?language=it&q=haus", "/it/corpus/vocabulary"},
			{"/vocabulary?language=fr&term=gehen", "/de/corpus/concordance?term=gehen"},
		} {
			response := getAs(t, h, tc.from, cookies)
			assert.Equal(t, http.StatusSeeOther, response.Code, tc.from)
			assert.Equal(t, tc.to, response.Header().Get("Location"), tc.from)
		}
	})

	t.Run("a stale language prefix falls back under the Last study language with its landing semantics", func(t *testing.T) {
		for _, tc := range []struct{ from, to string }{
			{"/fr/corpus", "/de/corpus/vocabulary"},
			{"/fr/corpus?q=haus", "/de/corpus/vocabulary"},
			{"/fr/corpus?term=gehen", "/de/corpus/concordance?term=gehen"},
			{"/fr/corpus?term=", "/de/corpus/concordance?term="},
			{"/fr/corpus/vocabulary?q=haus", "/de/corpus/vocabulary"},
			{"/fr/corpus/held", "/de/corpus/vocabulary"},
			{"/fr/corpus/concordance?term=gehen", "/de/corpus/concordance?term=gehen"},
		} {
			response := getAs(t, h, tc.from, cookies)
			assert.Equal(t, http.StatusSeeOther, response.Code, tc.from)
			assert.Equal(t, tc.to, response.Header().Get("Location"), tc.from)
		}
	})
}

// TestCorpusLanguageChange holds ADR 0131's picker rule for the Corpus views:
// the picker opens the chosen language's Vocabulary from Vocabulary, the held
// page and Corpus, and Concordance from Concordance or Sentence study, always
// dropping the address's query and language-specific details.
func TestCorpusLanguageChange(t *testing.T) {
	t.Parallel()
	h, cookies, _, _, _, book := languageContextHandler(t)

	t.Run("the Vocabulary picker opens the new language's Vocabulary without the query", func(t *testing.T) {
		page := getAs(t, h, "/de/corpus/vocabulary?book="+book.ID+"&q=ha", cookies)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		assert.Contains(t, page.Body.String(), `name="to" value="vocabulary"`)
		response := getAs(t, h, "/study-language?to=vocabulary&lang=it&book="+book.ID+"&q=ha&page=2", cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/it/corpus/vocabulary", response.Header().Get("Location"))
	})

	t.Run("the held page picker opens the new language's Vocabulary without the query", func(t *testing.T) {
		page := getAs(t, h, "/de/corpus/held", cookies)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		assert.Contains(t, page.Body.String(), `name="to" value="corpus-held"`)
		response := getAs(t, h, "/study-language?to=corpus-held&lang=it&message=kept", cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/it/corpus/vocabulary", response.Header().Get("Location"))
	})

	t.Run("the Corpus kind lands on Vocabulary", func(t *testing.T) {
		response := getAs(t, h, "/study-language?to=corpus&lang=it&term=haus", cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/it/corpus/vocabulary", response.Header().Get("Location"))
	})

	t.Run("the Concordance and Sentence study pickers open Concordance", func(t *testing.T) {
		page := getAs(t, h, "/de/corpus/concordance?term=haus", cookies)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		assert.Contains(t, page.Body.String(), `name="to" value="concordance"`)
		for _, kind := range []string{"concordance", "sentence-study"} {
			response := getAs(t, h, "/study-language?to="+kind+"&lang=it&term=haus&page=2", cookies)
			assert.Equal(t, http.StatusSeeOther, response.Code, kind)
			assert.Equal(t, "/it/corpus/concordance", response.Header().Get("Location"), kind)
		}
	})
}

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

// TestAnalyzedMultiwordTokenShowsOnceInSentenceStudy runs a fake analyzer's
// "Er geht zum Haus." (zum expanded to zu + dem) through analysis persistence,
// then requests Sentence study over HTTP.
func TestAnalyzedMultiwordTokenShowsOnceInSentenceStudy(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	ctx := t.Context()
	pool := s.store.Pool()
	fixture := analyzeZumBook(t, s, "multiword-source", zumMultiword)
	book, runID, corpusID, unitID := fixture.book, fixture.runID, fixture.corpusID, fixture.unitID

	query := url.Values{"book": {book.ID}, "run": {runID}, "corpus": {corpusID}, "unit": {unitID}, "sentence": {"0"}, "target": {"1"}}
	response := getAs(t, s.h, "/de/corpus/concordance/sentence?"+query.Encode(), s.aliceCookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	body := response.Body.String()
	_, after, _ := strings.Cut(body, `<p class="sentence-study-line">`)
	line, _, _ := strings.Cut(after, "</p>")

	assert.Equal(t, 1, strings.Count(line, ">zum<"), "zum is shown once")
	assert.Contains(t, line, ">zu<")
	assert.Contains(t, line, ">dem<")
	assert.Contains(t, line, "SG.N.DAT", "dem keeps its own morphology")
	assert.NotContains(t, body, "could not be aligned safely", "no word of zum degrades")

	t.Run("Book vocabulary counts do not include the written form", func(t *testing.T) {
		var tokens, zum int64
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE surface='zum' OR canonical_lemma='zum') FROM corpus_tokens WHERE analysis_run_id=$1`, runID).Scan(&tokens, &zum))
		assert.Equal(t, int64(5), tokens)
		assert.Zero(t, zum)
		rows, err := pool.Query(ctx, `SELECT canonical_lemma FROM vocabulary_browse_counts WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 ORDER BY canonical_lemma`, s.alice.ID, book.ID, runID)
		require.NoError(t, err)
		defer rows.Close()
		var lemmas []string
		for rows.Next() {
			var lemma string
			require.NoError(t, rows.Scan(&lemma))
			lemmas = append(lemmas, lemma)
		}
		require.NoError(t, rows.Err())
		assert.Equal(t, []string{"gehen", "haus"}, lemmas, "the same content-word counts as without the Multiword token")
	})
}

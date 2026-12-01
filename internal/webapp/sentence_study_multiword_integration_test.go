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

// TestSentenceStudyShowsAMultiwordTokenOnceWithItsWords reads a stored analysis
// of "Er geht zum Haus." in which zum is expanded to zu + dem, and the same
// sentence of an analysis stored without Multiword tokens.
func TestSentenceStudyShowsAMultiwordTokenOnceWithItsWords(t *testing.T) {
	s := newLookupsSetup(t)
	ctx := t.Context()
	book, _, runID := seedTextBook(t, ctx, s.store, s.alice.ID, "multiword", "Er geht zum Haus.")
	pool := s.store.Pool()
	var corpusID, unitID string
	require.NoError(t, pool.QueryRow(ctx, `SELECT corpus_id::text, unit_id FROM corpus_sentences WHERE analysis_run_id=$1 AND sentence_ordinal=0`, runID).Scan(&corpusID, &unitID))
	require.NoError(t, s.store.SetActiveStudyLanguage(ctx, s.alice.ID, "de"))

	study := func(t *testing.T) string {
		t.Helper()
		query := url.Values{"book": {book.ID}, "run": {runID}, "corpus": {corpusID}, "unit": {unitID}, "sentence": {"0"}, "target": {"1"}}
		response := getAs(t, s.h, "/de/corpus/concordance/sentence?"+query.Encode(), s.aliceCookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		return response.Body.String()
	}
	line := func(body string) string {
		_, after, _ := strings.Cut(body, `<p class="sentence-study-line">`)
		line, _, _ := strings.Cut(after, "</p>")
		return line
	}

	t.Run("an analysis without Multiword tokens renders as before", func(t *testing.T) {
		body := study(t)
		assert.NotContains(t, body, "sentence-study-multiword")
		assert.Contains(t, line(body), "zum")
	})

	// Expand zum (token 2) into zu and dem, which share its span.
	_, err := pool.Exec(ctx, `UPDATE corpus_tokens SET token_ordinal=4 WHERE analysis_run_id=$1 AND sentence_ordinal=0 AND surface='Haus'`, runID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE corpus_tokens SET surface='zu', raw_lemma='zu', canonical_lemma='zu', upos='ADP' WHERE analysis_run_id=$1 AND sentence_ordinal=0 AND surface='zum'`, runID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset)
		SELECT owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,3,'dem','der','der','DET',dependency,head,'{"Case":"Dat","Gender":"Neut","Number":"Sing"}',start_offset,end_offset
		  FROM corpus_tokens WHERE analysis_run_id=$1 AND sentence_ordinal=0 AND surface='zu'`, runID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO corpus_multiword_tokens(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,written_form,start_offset,end_offset)
		SELECT owner_id,analysis_run_id,corpus_id,sentence_ordinal,2,3,'zum',start_offset,end_offset
		  FROM corpus_tokens WHERE analysis_run_id=$1 AND sentence_ordinal=0 AND surface='zu'`, runID)
	require.NoError(t, err)

	t.Run("the written form is shown once with its words beneath", func(t *testing.T) {
		body := study(t)
		morphology := line(body)
		assert.Equal(t, 1, strings.Count(body, `class="sentence-study-multiword"`))
		assert.Equal(t, 1, strings.Count(morphology, ">zum<"))
		assert.Contains(t, morphology, ">zu<")
		assert.Contains(t, morphology, ">dem<")
		assert.Contains(t, morphology, "SG.N.DAT")
		assert.NotContains(t, body, "could not be aligned safely")
	})

	t.Run("a Multiword token adds no vocabulary", func(t *testing.T) {
		var tokens, zum int64
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE surface='zum') FROM corpus_tokens WHERE analysis_run_id=$1`, runID).Scan(&tokens, &zum))
		assert.Equal(t, int64(5), tokens, "Er, geht, zu, dem, Haus")
		assert.Zero(t, zum)
	})
}

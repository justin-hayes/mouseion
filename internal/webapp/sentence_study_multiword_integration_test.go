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

// TestSentenceStudyOfAnAnalysisWithoutMultiwordTokensRendersAsBefore reads the
// sentence of "Er geht zum Haus." analysed with zum as one word.
func TestSentenceStudyOfAnAnalysisWithoutMultiwordTokensRendersAsBefore(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	fixture := analyzeZumBook(t, s, "multiword-plain", zumOneWord)
	query := url.Values{"book": {fixture.book.ID}, "run": {fixture.runID}, "corpus": {fixture.corpusID}, "unit": {fixture.unitID}, "sentence": {"0"}, "target": {"1"}}
	response := getAs(t, s.h, "/de/corpus/concordance/sentence?"+query.Encode(), s.aliceCookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	body := response.Body.String()
	_, after, _ := strings.Cut(body, `<p class="sentence-study-line">`)
	line, _, _ := strings.Cut(after, "</p>")

	assert.NotContains(t, body, "sentence-study-multiword")
	assert.Contains(t, line, "zum")
}

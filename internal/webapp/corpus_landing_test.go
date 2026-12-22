package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCorpusLandingRedirects(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSession(t)
	require.NoError(t, store.SetActiveStudyLanguage(context.Background(), fixtures.OwnerID, "de"))
	for _, tc := range []struct{ from, to string }{
		{"/de/corpus", "/de/corpus/vocabulary"},
		{"/de/corpus?q=haus", "/de/corpus/vocabulary"},
		{"/de/corpus?term=haus", "/de/corpus/concordance?term=haus"},
		{"/it/vocabulary", "/it/corpus/vocabulary"},
		{"/it/vocabulary?term=andare", "/it/corpus/concordance?term=andare"},
		{"/it/vocabulary/concordance?term=andare", "/it/corpus/concordance?term=andare"},
		{"/vocabulary", "/de/corpus/vocabulary"},
		{"/vocabulary?q=haus", "/de/corpus/vocabulary"},
		{"/vocabulary?term=haus&as=lemma", "/de/corpus/concordance?as=lemma&term=haus"},
		{"/vocabulary?language=it&term=andare", "/it/corpus/concordance?term=andare"},
	} {
		response := getAs(t, h, tc.from, cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code, tc.from)
		assert.Equal(t, tc.to, response.Header().Get("Location"), tc.from)
	}
}

func TestUnprefixedVocabularyWithoutAStudyLanguageRedirectsToReading(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/vocabulary?term=haus", nil)
	response := httptest.NewRecorder()
	(&Handler{}).unprefixedVocabularyRedirect(response, request)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/reading", response.Header().Get("Location"))
}

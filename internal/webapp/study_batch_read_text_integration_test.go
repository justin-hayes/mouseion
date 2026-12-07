//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/reqtiming"
	"github.com/stretchr/testify/require"
)

// queryCount is how many times the named query ran in the recorded request.
func queryCount(names []string, name string) int {
	count := 0
	for _, recorded := range names {
		if recorded == name {
			count++
		}
	}
	return count
}

// TestStudyBatchOfferAndTakeEachReadReadTextOnce holds that a request offering
// or taking a New-word batch derives Read text once, not once to keep the
// material in Read text and again for the reading signals (#3453).
func TestStudyBatchOfferAndTakeEachReadReadTextOnce(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))

	t.Run("a batch offer reads Read text once", func(t *testing.T) {
		ctx, recorder := reqtiming.NewContext(t.Context())
		offer := getAsIn(ctx, s.h, "/de/study", s.cookies)
		require.Equal(t, http.StatusOK, offer.Code)
		require.Contains(t, offer.Body.String(), "10 new words are ready to learn.")
		require.Equal(t, 1, readTextReads(recorder))
	})
	t.Run("a batch take reads Read text once", func(t *testing.T) {
		ctx, recorder := reqtiming.NewContext(t.Context())
		response := s.postIn(ctx, "/study/batches/take", url.Values{"language": {"de"}})
		require.Equal(t, http.StatusSeeOther, response.Code)
		require.Equal(t, 1, readTextReads(recorder))
		require.Len(t, s.progress(), 10)
	})
}

// postIn is post under a context, so a test can trace the request's queries.
func (s *studyHarness) postIn(ctx context.Context, path string, form url.Values) *httptest.ResponseRecorder {
	s.t.Helper()
	form.Set("csrf_token", s.cookies[0].Value)
	request := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, cookie := range s.cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	s.h.ServeHTTP(response, request)
	return response
}

// readTextReads is how many times the request derived Read text from the
// Read span sentences.
func readTextReads(recorder *reqtiming.Recorder) int {
	names := make([]string, 0)
	for _, query := range recorder.Queries() {
		names = append(names, query.Name)
	}
	return queryCount(names, "ListReadSpanSentenceCandidatesForBooks")
}

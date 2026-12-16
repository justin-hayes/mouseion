//go:build integration

package webapp

import (
	"net/http"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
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

// TestStudyDailyPlanCreationReadsReadTextOnce holds that making the day's plan
// derives Read text once, not once to keep material in Read text and again for
// the reading signals (#3453).
func TestStudyDailyPlanCreationReadsReadTextOnce(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9))

	ctx, recorder := reqtiming.NewContext(t.Context())
	page := getAsIn(ctx, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	require.Contains(t, page.Body.String(), "Show answer", "the first planned new word is served")
	require.Equal(t, 2, readTextReads(recorder), "plan creation and first presentation each derive Read text once")
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	newWords := 0
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord && item.Active() {
			newWords++
		}
	}
	require.Equal(t, 10, newWords)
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

//go:build integration && budget

package webapp

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// evidenceScaleDeadline is how long the Study evidence page may take on the
// evidence-scale fixture. The language-wide derivation reads every Encounter in the
// Books, so unlike the candidate pages it grows with text already read. On the
// fixture it measured about 2.6 s before the fixes here and about 0.85-1.0 s
// after them on a 16-core machine; the budget keeps headroom for a loaded CI
// machine while still catching a return to an unscalable pass. The CI runner
// measured 1.9 s, still below the unscalable 2.6 s.
const evidenceScaleDeadline = 2500 * time.Millisecond

// TestStudyEvidencePageStaysFastOnTheScaleLibrary measures the language-wide
// derived read on months of reading: four novel-length analysed Books, 5,000
// placed Read spans over most of their 400,000 tokens, 3,000 resolved Lookups
// and 3,000 words of Study history.
//
//nolint:paralleltest // it holds page requests to wall-clock budgets, which concurrent tests would distort.
func TestStudyEvidencePageStaysFastOnTheScaleLibrary(t *testing.T) {
	s := newStudyHarness(t)
	s.seedEvidenceScale()

	// A first request warms the connection pool and Postgres plans; the timed
	// requests are the page as a learner sees it repeatedly.
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study/evidence", s.cookies).Code)
	t.Logf("the evidence scale fixture holds %d Books (%d tokens), %d spans and %d lookups",
		evidenceScaleBooks, evidenceScaleBooks*evidenceScaleSentencesPerBook*evidenceScaleTokensPerSentence,
		evidenceScaleBooks*evidenceScaleSpansPerBook, evidenceScaleLookups)
	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)
	var page *httptest.ResponseRecorder
	runs := make([]time.Duration, repetitions)
	for i := range runs {
		started := time.Now()
		page = getAs(t, s.h, "/de/study/evidence", s.cookies)
		runs[i] = time.Since(started)
		t.Log(testutil.BudgetRunLog("the Study evidence page", i+1, repetitions, runs[i]))
	}
	fastest := testutil.FastestRun(runs)
	t.Log(testutil.BudgetVerdictLog("the Study evidence page", fastest, repetitions, evidenceScaleDeadline))
	t.Run("the Study evidence page answers", func(t *testing.T) {
		require.Equal(t, http.StatusOK, page.Code)
		require.Contains(t, page.Body.String(), `data-study-state="Mature, in a form Study has shown"`)
	})
	t.Run("the Study evidence page stays within the deadline", func(t *testing.T) {
		require.Less(t, fastest, evidenceScaleDeadline, "the Study evidence page took %s", fastest)
	})
}

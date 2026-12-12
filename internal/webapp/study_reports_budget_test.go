//go:build integration && budget

package webapp

import (
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // it holds page requests to wall-clock budgets, which concurrent tests would distort.
func TestStudyTodayWithOpenReportsStaysFastOnTheScaleLibrary(t *testing.T) {
	s := newScaleReportsStudyHarness(t, studyScaleIdentities)
	s.twoReviewsDue()
	s.report(s.currentCard(), "wrong_word", "")
	s.clock.Set(s.clock.Now().Add(time.Minute))
	s.settle()
	s.timedPage("Today with an open report")
	s.within("the Reported words page", func() int { return getAs(t, s.h, "/de/study/reports", s.cookies).Code })
	s.timedPost("reporting a word", "/study/reports", url.Values{"language": {"de"}, "progress": {s.currentCard().ID}, "reps": {"1"}, "kind": {"wrong_word"}, "note": {"x"}})
}

// TestStudyReportReconciliationWorkGrowsWithOpenReportsNotTheDeployedLibrary is
// the deployed-scale sweep of
// TestStudyReportReconciliationWorkGrowsWithOpenReportsNotTheLibrary: both
// libraries prepare the same twelve words and report every one, so only the
// library inventory differs, and Today's reconciliation must stay bounded by
// the open reports rather than scan the candidates (ADR 0135 §2). The nightly
// budget run holds the 250,000-identity library; PRs run the fifth-size pair.
//
//nolint:paralleltest // it shares the nightly run with wall-clock budget tests, which concurrent work would distort.
func TestStudyReportReconciliationWorkGrowsWithOpenReportsNotTheDeployedLibrary(t *testing.T) {
	small, smallReported := reportedTodayOnALibrary(t, studyScaleIdentities/5)
	large, largeReported := reportedTodayOnALibrary(t, studyScaleIdentities)

	require.Equal(t, len(twelveWords), smallReported, "the smaller library reports every prepared word")
	require.Equal(t, len(twelveWords), largeReported, "the larger library reports every prepared word")
	require.Equal(t, smallReported, largeReported, "both libraries report the same prepared words")
	require.Positive(t, small.Total)
	factor := float64(large.Total) / float64(small.Total)
	// measured 1,175-1,222 blocks on 50,000 identities and 1,125-1,135 on
	// 250,000: factor 0.93-0.96. A reconciliation that scans the candidates
	// per report measured 11,726 and 95,901 blocks here, factor 8.18.
	t.Logf("Today with every word reported: %d blocks on %d identities and %d blocks on %d identities: factor %.2f",
		small.Total, studyScaleIdentities/5, large.Total, studyScaleIdentities, factor)
	require.LessOrEqual(t, factor, 2.0, "Today touched %d blocks on %d identities and %d blocks on %d identities, %.2f times as much on the larger library",
		small.Total, studyScaleIdentities/5, large.Total, studyScaleIdentities, factor)
}

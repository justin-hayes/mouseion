//go:build integration && budget

package webapp

import (
	"net/url"
	"testing"
	"time"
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
// budget run holds the 250,000-identity library; PRs run the twenty-fifth and
// fifth sizes.
//
//nolint:paralleltest // it clones a deployed-scale fixture, and staying in the nightly run's sequential group keeps that build from competing with other tests for the server.
func TestStudyReportReconciliationWorkGrowsWithOpenReportsNotTheDeployedLibrary(t *testing.T) {
	// measured 1,237-1,245 blocks on both 50,000 and 250,000 identities: factor
	// 1.00. A reconciliation that scans the candidates per report measured
	// 11,726 and 95,901 blocks here, factor 8.18.
	requireReconciliationBounded(t, reconciliationLargeIdentities, studyScaleIdentities)
}

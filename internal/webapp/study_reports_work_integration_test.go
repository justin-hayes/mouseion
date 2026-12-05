//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestStudyReportsWorkWithOneOpenReportOnTheScaleLibrary is the database-work
// counterpart of TestStudyTodayWithOpenReportsStaysFastOnTheScaleLibrary. It
// seeds the same fixture and holds Today with an open report, the Reported
// words page, and reporting a word to a block budget each. It runs in the
// ordinary parallel integration suite, so a return to the full Study candidate
// scan (#2707) fails a blocking check.
//
// The budgets are three times the measured value for Today, where a
// reconciliation that scans the candidates measured about seven times it, and
// three times the measured value for the Reported words page and the report
// action, which that scan does not touch. The measured and injected values are
// recorded beside each budget.
func TestStudyReportsWorkWithOneOpenReportOnTheScaleLibrary(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	reported := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.report(reported, "wrong_word", "").Code)
	s.inflateLibrary(studyScaleIdentities)
	s.clock.Set(s.clock.Now().Add(time.Minute))
	s.settle()
	s.quiesce()
	require.Len(t, s.openReports(), 1)

	// measured 1,053 blocks; a candidate scan per report measured 7,323
	s.workPage("Today with an open report", 3_200, "/de/study")
	require.Len(t, s.openReports(), 1, "the occurrence still resolves, so the report stays open")
	// measured 189 blocks; the candidate scan leaves this page at 142
	s.workPage("the Reported words page", 570, "/de/study/reports")
	next := s.currentCard()
	// measured 206 blocks; the candidate scan leaves the action at 152
	s.workPost("reporting a word", 620, "/study/reports", url.Values{"language": {"de"}, "progress": {next.ID}, "reps": {"1"}, "kind": {"wrong_word"}, "note": {"x"}})

	reports := s.openReports()
	require.Len(t, reports, 2, "reporting the next word records its report")
	progressIDs := make([]string, 0, len(reports))
	notes := make(map[string]string, len(reports))
	for _, report := range reports {
		progressIDs = append(progressIDs, report.ProgressID)
		notes[report.ProgressID] = report.Note
	}
	held := s.progressByID(next.ID).Held
	t.Run("both reported words have an open report", func(t *testing.T) {
		require.ElementsMatch(t, []string{reported.ID, next.ID}, progressIDs)
	})
	t.Run("the new report keeps its note", func(t *testing.T) {
		require.Equal(t, "x", notes[next.ID])
	})
	t.Run("reporting the next word holds it", func(t *testing.T) {
		require.True(t, held)
	})
}

// TestStudyReportReconciliationWorkGrowsWithOpenReportsNotTheLibrary is the
// database-work counterpart of
// TestStudyReportReconciliationIsBoundedByOpenReportsOnTheScaleLibrary. Both
// libraries prepare the same twelve words and report every one, so the
// open-report count is equal; only the library inventory differs. Today's
// reconciliation must be bounded by the open reports, never a scan of the
// candidates, so the two measurements stay within a small factor of each other
// (ADR 0135 §2).
func TestStudyReportReconciliationWorkGrowsWithOpenReportsNotTheLibrary(t *testing.T) {
	t.Parallel()
	small, smallReported := reportedTodayOnALibrary(t, studyScaleIdentities/5)
	large, largeReported := reportedTodayOnALibrary(t, studyScaleIdentities)

	require.Equal(t, len(twelveWords), smallReported, "the smaller library reports every prepared word")
	require.Equal(t, len(twelveWords), largeReported, "the larger library reports every prepared word")
	require.Equal(t, smallReported, largeReported, "both libraries report the same prepared words")
	require.Positive(t, small.Total)
	factor := float64(large.Total) / float64(small.Total)
	// measured 5,972 blocks on 50,000 identities and 5,161 on 250,000:
	// factor 0.86. A reconciliation that scans the candidates per report
	// measured 38,996 and 108,995 blocks here, factor 2.80.
	t.Logf("Today with every word reported: %d blocks on %d identities and %d blocks on %d identities: factor %.2f",
		small.Total, studyScaleIdentities/5, large.Total, studyScaleIdentities, factor)
	require.LessOrEqual(t, factor, 2.0, "Today touched %d blocks on %d identities and %d blocks on %d identities, %.2f times as much on the larger library",
		small.Total, studyScaleIdentities/5, large.Total, studyScaleIdentities, factor)
}

// reportedTodayOnALibrary seeds a library of identities whose twelve prepared
// words are all reported, then measures Today with every report open. Each size
// needs its own harness: inflateLibrary is additive, so a second inflation on
// one database would measure a third size.
func reportedTodayOnALibrary(t *testing.T, identities int) (testutil.DatabaseWork, int) {
	t.Helper()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.inflateLibrary(identities)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.settle()
	s.introduceAllGotIt()
	// The first batch holds ten of the twelve prepared words; take and answer
	// the short second batch so every prepared word is reviewed and reportable.
	s.take()
	s.gradeAll()
	require.Len(t, s.progress(), len(twelveWords))
	s.clock.Advance(24 * time.Hour)
	reported := 0
	for _, word := range s.progress() {
		require.Equal(t, http.StatusSeeOther, s.report(word, "wrong_word", "").Code)
		reported++
	}
	require.Equal(t, len(twelveWords), reported, "every prepared word is reported")
	require.Len(t, s.openReports(), reported)
	// Reporting enqueues preparation, and pg_stat_statements counts every
	// statement in the test's database. Settle the jobs, then stop the River
	// client so the jobs the measured request enqueues cannot run during it.
	s.settle()
	s.quiesce()

	// measured 5,972 blocks on 50,000 identities and 5,161 on 250,000; the
	// per-report candidate scan measured 38,996 and 108,995 (over five times
	// each), so three times headroom
	work, _ := s.workPage(fmt.Sprintf("Today with every word reported on %d identities", identities), 18_500, "/de/study")
	require.Len(t, s.openReports(), reported, "the occurrences are unchanged, so every report stays open")
	return work, reported
}

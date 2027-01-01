//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestStudyReportsWorkWithOneOpenReportOnTheScaleLibrary is the database-work
// counterpart of TestStudyTodayWithOpenReportsStaysFastOnTheScaleLibrary. It
// clones the same fixture and holds Today with an open report, the Reported
// words page, and reporting a word to a block budget each. It runs in the
// ordinary parallel integration suite, so a return to the full Study candidate
// scan (#2707) fails a blocking check.
//
// Each budget is about three times the measured value. A reconciliation that
// scans the candidates measured about thirty times Today's value; it does not
// touch the Reported words page or the report action. The measured and
// injected values are recorded beside each budget.
func TestStudyReportsWorkWithOneOpenReportOnTheScaleLibrary(t *testing.T) {
	t.Parallel()
	s := newScaleReportsStudyHarness(t, studyScaleIdentities)
	s.twoReviewsDue()
	reported := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.report(reported, "wrong_word", "").Code)
	s.clock.Set(s.clock.Now().Add(time.Minute))
	s.settle()
	require.Len(t, s.openReports(), 1)

	// measured 204-258 blocks; a candidate scan per report measured 6,620
	s.workPage("Today with an open report", 780)
	require.Len(t, s.openReports(), 1, "the occurrence still resolves, so the report stays open")
	// measured 40-42 blocks; the candidate scan leaves this page at 39
	s.workRepeatablePage("the Reported words page", 130, "/de/study/reports")
	next := s.currentCard()
	// measured 68-126 blocks; the candidate scan leaves the action at 70
	s.workPost("reporting a word", 380, "/study/reports", url.Values{"language": {"de"}, "progress": {next.ID}, "reps": {"1"}, "material": {next.MaterialID}, "kind": {"wrong_word"}, "note": {"x"}})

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

// prTimeReconciliationIdentities are the library sizes the PR-time
// reconciliation sweep compares: a twenty-fifth and a fifth of the
// deployed-scale library, the same fivefold ratio as the nightly pair, small
// enough that every PR can run them. A candidate scan per report measured
// 3,478 blocks on the smaller and 11,172 on the larger, so the budget on the
// larger still catches it; the nightly sweep holds the deployed sizes.
const (
	reconciliationSmallIdentities = studyScaleIdentities / 25
	reconciliationLargeIdentities = studyScaleIdentities / 5
)

// TestStudyReportReconciliationWorkGrowsWithOpenReportsNotTheLibrary is the
// database-work counterpart of
// TestStudyReportReconciliationIsBoundedByOpenReportsOnTheScaleLibrary. Both
// libraries prepare the same twelve words and report every one, so the
// open-report count is equal; only the library inventory differs. Today's
// reconciliation must be bounded by the open reports, never a scan of the
// candidates, so the two measurements stay within a small factor of each other
// (ADR 0135 §2).
//
// The two libraries here are a twenty-fifth and a fifth of the nightly sweep's
// (TestStudyReportReconciliationWorkGrowsWithOpenReportsNotTheDeployedLibrary
// in the budget build), which keeps the pair cheap enough for every PR while a
// candidate scan per report still fails the larger library's work budget.
func TestStudyReportReconciliationWorkGrowsWithOpenReportsNotTheLibrary(t *testing.T) {
	t.Parallel()
	// measured 1,236-1,247 blocks on both 10,000 and 50,000 identities: factor
	// 1.00. A reconciliation that scans the candidates per report measured
	// 3,478 blocks on 10,000 identities and 11,172 on 50,000: the larger
	// library's 3,700-block budget fails first, and the factor of 3.21 would
	// also exceed 2.0.
	requireReconciliationBounded(t, reconciliationSmallIdentities, reconciliationLargeIdentities)
}

// requireReconciliationBounded holds that Today's reconciliation is bounded by
// the open reports rather than the library: both sizes report the same twelve
// prepared words, so only their inventory differs. It measures Today with every
// report open on each size and fails when the larger library's work grows past
// a small factor, or past the work budget reportedTodayOnALibrary enforces.
func requireReconciliationBounded(t *testing.T, smallIdentities, largeIdentities int) {
	t.Helper()
	small, smallReported := reportedTodayOnALibrary(t, smallIdentities)
	large, largeReported := reportedTodayOnALibrary(t, largeIdentities)

	require.Equal(t, len(twelveWords), smallReported, "the smaller library reports every prepared word")
	require.Equal(t, len(twelveWords), largeReported, "the larger library reports every prepared word")
	require.Equal(t, smallReported, largeReported, "both libraries report the same prepared words")
	require.Positive(t, small.Total)
	factor := float64(large.Total) / float64(small.Total)
	t.Logf("Today with every word reported: %d blocks on %d identities and %d blocks on %d identities: factor %.2f",
		small.Total, smallIdentities, large.Total, largeIdentities, factor)
	require.LessOrEqual(t, factor, 2.0, "Today touched %d blocks on %d identities and %d blocks on %d identities, %.2f times as much on the larger library",
		small.Total, smallIdentities, large.Total, largeIdentities, factor)
}

// reportedTodayOnALibrary seeds a library of identities whose twelve prepared
// words are all reported, then measures Today with every report open. Each size
// comes from its own template: the fixture is the template's, so a harness
// cannot measure a second size on the same database.
func reportedTodayOnALibrary(t *testing.T, identities int) (testutil.DatabaseWork, int) {
	t.Helper()
	s := newScaleLibraryStudyHarness(t, identities)
	s.clock.Set(berlinTime(t, 25, 9))
	s.settle()
	require.NoError(t, s.store.SetStudyNewWordsPerDay(s.ctx, s.owner.ID, "de", 30, s.clock.Now()))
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
	// statement in the test's database. Settle, which opens Today and works the
	// jobs it queues, so the measured request's own jobs cannot run during it.
	s.settle()

	// measured 1,236-1,247 blocks on 10,000, 50,000 and 250,000 identities;
	// a per-report candidate scan measured 11,172-11,726 blocks on 50,000, so
	// about three times headroom. With every word reported the plan has never
	// held an entry, so it stays empty and Today reconciles the reports and
	// shows its ordinary empty state (ADR 0193 A4).
	work, response := s.workWithin(fmt.Sprintf("Today with every word reported on %d identities", identities), 3_700,
		func() *httptest.ResponseRecorder { return getAs(s.t, s.h, "/de/study", s.cookies) }, http.StatusOK)
	require.Contains(t, response.Body.String(), `id="study-idle"`, "a never-held plan shows its ordinary empty state")
	require.Len(t, s.openReports(), reported, "the occurrences are unchanged, so every report stays open")
	return work, reported
}

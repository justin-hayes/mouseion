//go:build integration && budget

package webapp

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyScaleDeadline is how long the Study page and its actions may take on a
// library the size of the deployed one (#2707). The budget tests run without
// coverage or the race detector, so the measurement is not inflated (#3143).
const studyScaleDeadline = 300 * time.Millisecond

// budgetRuns is how many times a repeatable timed operation runs, from
// MOUSEION_TEST_BUDGET_REPETITIONS; unset means once.
func (s *studyHarness) budgetRuns() int {
	s.t.Helper()
	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(s.t, err)
	return repetitions
}

// within runs a repeatable request the configured number of times, logs every
// run, and judges the fastest against the deadline.
func (s *studyHarness) within(what string, request func() int, want int) {
	s.t.Helper()
	repetitions := s.budgetRuns()
	codes := make([]int, repetitions)
	runs := make([]time.Duration, repetitions)
	for i := range runs {
		started := time.Now()
		codes[i] = request()
		runs[i] = time.Since(started)
		s.t.Log(testutil.BudgetRunLog(what, i+1, repetitions, runs[i]))
	}
	fastest := testutil.FastestRun(runs)
	s.t.Log(testutil.BudgetVerdictLog(what, fastest, repetitions, studyScaleDeadline))
	s.t.Run(what+" answers", func(t *testing.T) {
		require.Equal(t, slices.Repeat([]int{want}, repetitions), codes)
	})
	s.t.Run(what+" stays within the deadline", func(t *testing.T) {
		require.Less(t, fastest, studyScaleDeadline, "%s took %s on the scale library", what, fastest)
	})
}

// withinOnce times an operation that changes state, so it runs once and the
// log says why.
func (s *studyHarness) withinOnce(what string, request func() int, want int) {
	s.t.Helper()
	started := time.Now()
	code := request()
	elapsed := time.Since(started)
	s.t.Log(testutil.BudgetSingleRunLog(what, elapsed))
	s.t.Log(testutil.BudgetVerdictLog(what, elapsed, 1, studyScaleDeadline))
	s.t.Run(what+" answers", func(t *testing.T) {
		require.Equal(t, want, code)
	})
	s.t.Run(what+" stays within the deadline", func(t *testing.T) {
		require.Less(t, elapsed, studyScaleDeadline, "%s took %s on the scale library", what, elapsed)
	})
}

func (s *studyHarness) timedPage(what string) {
	s.t.Helper()
	s.within(what, func() int { return getAs(s.t, s.h, "/de/study", s.cookies).Code }, http.StatusOK)
}

func (s *studyHarness) timedPost(what, path string, form url.Values) {
	s.t.Helper()
	s.withinOnce(what, func() int { return s.post(path, form).Code }, http.StatusSeeOther)
}

//nolint:paralleltest // it holds page requests to wall-clock budgets, which concurrent tests would distort.
func TestStudyBatchScreenAndActionsAvoidTheFullCandidateScanOnTheScaleLibrary(t *testing.T) {
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.inflateLibrary(studyScaleIdentities)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.settle()

	s.timedPage("the new-batch screen")
	assert.Equal(t, 1, s.ledger().Offered)
	s.timedPost("declining the batch", "/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	assert.Equal(t, 1, s.ledger().Declined)
	s.timedPage("the finished state after declining")
	s.timedPost("taking the declined batch", "/study/batches/take", url.Values{"language": {"de"}})
	assert.Len(t, s.progress(), 10, "the batch is the ten words that are ready, first in stream order")
}

// TestStudyReportReconciliationIsBoundedByOpenReportsOnTheScaleLibrary holds a
// batch of reported words on the scale library and holds that Today's
// reconciliation of them, and the one a Lemma decision triggers, cost a bounded
// number of token lookups per report, never a scan of the candidates.
//
//nolint:paralleltest // it holds page requests to wall-clock budgets, which concurrent tests would distort.
func TestStudyReportReconciliationIsBoundedByOpenReportsOnTheScaleLibrary(t *testing.T) {
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.inflateLibrary(studyScaleIdentities / 5)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.settle()
	s.introduceAllGotIt()
	s.clock.Advance(24 * time.Hour)
	reported := 0
	for _, word := range s.progress() {
		require.Equal(t, http.StatusSeeOther, s.report(word, "wrong_word", "").Code)
		reported++
	}
	require.Len(t, s.openReports(), reported)
	require.Greater(t, reported, 5)

	s.timedPage("Today with every word reported")
	assert.Len(t, s.openReports(), reported, "the occurrences are unchanged, so every report stays open")
	s.timedPage("Today again")
	s.within("the Reported words page", func() int { return getAs(t, s.h, "/de/study/reports", s.cookies).Code }, http.StatusOK)
}

// TestReadingWithTheStudyTodayPanelStaysWithinBudgetOnTheScaleLibrary holds
// the Study today panel on Reading to the Study page's budget at the same
// learner scale (#3196). Reading's own cost at that scale is not the panel's, so
// the panel is measured by what it adds: Reading with the language Paused (no
// panel, and the plan prepares no offer) against Reading with it Acquiring.
//
//nolint:paralleltest // it holds page requests to wall-clock budgets, which concurrent tests would distort.
func TestReadingWithTheStudyTodayPanelStaysWithinBudgetOnTheScaleLibrary(t *testing.T) {
	s := newStudyHarness(t)
	book := s.preparedTwelve()
	seedProjectionCurrent(t, s.ctx, s.store, s.owner.ID, book.ID)
	s.inflateLibrary(studyScaleIdentities)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.settle()

	fastestReading := func() time.Duration {
		runs := make([]time.Duration, s.budgetRuns())
		for i := range runs {
			started := time.Now()
			require.Equal(t, http.StatusOK, getAs(t, s.h, "/reading", s.cookies).Code)
			runs[i] = time.Since(started)
			t.Log(testutil.BudgetRunLog("Reading", i+1, len(runs), runs[i]))
		}
		return testutil.FastestRun(runs)
	}
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusPaused, s.clock.Now()))
	_, _, shown := s.readingStudyToday()
	require.False(t, shown)
	without := fastestReading()

	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusAcquiring, s.clock.Now()))
	state, _, shown := s.readingStudyToday()
	require.True(t, shown, "the panel is present while the budget is measured")
	assert.Equal(t, "new-words", state)
	with := fastestReading()

	added := with - without
	t.Log(testutil.BudgetVerdictLog("the Study today panel on Reading", added, s.budgetRuns(), studyScaleDeadline))
	t.Logf("Reading took %s without the panel and %s with it", without, with)
	require.Less(t, added, studyScaleDeadline, "the Study today panel added %s to Reading on the scale library", added)
}

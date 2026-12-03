//go:build integration && budget

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"
)

func TestStudyTodayWithOpenReportsStaysFastOnTheScaleLibrary(t *testing.T) {
	// Not parallel: it holds page requests to wall-clock budgets, which concurrent tests would distort.
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	s.report(s.currentCard(), "wrong_word", "")
	s.inflateLibrary(studyScaleIdentities)
	s.clock.Set(s.clock.Now().Add(time.Minute))
	s.settle()
	s.timedPage("Today with an open report")
	s.within("the Reported words page", func() int { return getAs(t, s.h, "/de/study/reports", s.cookies).Code }, http.StatusOK)
	s.timedPost("reporting a word", "/study/reports", url.Values{"language": {"de"}, "progress": {s.currentCard().ID}, "reps": {"1"}, "kind": {"wrong_word"}, "note": {"x"}})
}

//go:build integration && budget

package webapp

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
)

// timedKeepGoingPage times a Keep going pull. The page does the same work on
// every visit, so the repeatable helper applies.
func (s *studyHarness) timedKeepGoingPage(what string) {
	s.t.Helper()
	s.within(what, func() int { return getAs(s.t, s.h, "/de/study/keep-going", s.cookies).Code })
}

// TestStudyKeepGoingPullStaysWithinTheDeadline holds a Keep going pull, which
// reads the language-wide reading signals on every visit, to the Study page
// deadline on the scale library.
//
//nolint:paralleltest // it holds page requests to wall-clock budgets, which concurrent tests would distort.
func TestStudyKeepGoingPullStaysWithinTheDeadline(t *testing.T) {
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.inflateLibrary(studyScaleIdentities)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.settle()
	// Make Today Done: take and answer the first batch, then decline the
	// second so no offer holds it open, and leave one Early review to score and
	// explain.
	s.take()
	s.gradeAll()
	s.post("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"2"}})
	s.seedEarlyReview("frueh", 5)

	s.timedKeepGoingPage("the Keep going pull")
	assert.Contains(t, s.keepGoingPage(), `id="study-card-heading"`, "a card is served")
}

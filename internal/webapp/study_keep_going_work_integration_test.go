//go:build integration

package webapp

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStudyKeepGoingWorkOnTheScaleLibrary is the database-work counterpart of
// TestStudyKeepGoingPullStaysWithinTheDeadline. It seeds the same fixture and
// holds a Keep going pull to a block budget. It runs in the ordinary parallel
// integration suite, so a return to reading the whole candidate library fails a
// blocking check.
func TestStudyKeepGoingWorkOnTheScaleLibrary(t *testing.T) {
	t.Parallel()
	s := newScaleWorkStudyHarness(t)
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
	s.prepare("de")

	// measured 476 blocks
	response := s.workRepeatablePage("the Keep going pull", 1_500, "/de/study/keep-going")
	require.Contains(t, response.Body.String(), `id="study-card-heading"`, "a card is served")
}

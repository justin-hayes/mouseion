//go:build integration

package webapp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStudyKeepGoingWorkOnTheScaleLibrary is the database-work counterpart of
// TestStudyKeepGoingPullStaysWithinTheDeadline. It clones the same fixture and
// holds a Keep going pull to a block budget. It runs in the ordinary parallel
// integration suite, so a return to reading the whole candidate library fails a
// blocking check.
func TestStudyKeepGoingWorkOnTheScaleLibrary(t *testing.T) {
	t.Parallel()
	s := newScaleLibraryStudyHarness(t, studyScaleIdentities)
	s.clock.Set(berlinTime(t, 25, 9))
	s.settle()
	// Make Today Done: prepare the stream, answer its planned entries, and
	// leave one Early review to score and explain.
	s.seedEarlyReview("frueh", 5)
	s.prepare("de")
	s.gradeAll()

	// measured 476 blocks
	response := s.workRepeatablePage("the Keep going pull", 1_500, "/de/study/keep-going")
	require.Contains(t, response.Body.String(), `id="study-card-heading"`, "a card is served")
}

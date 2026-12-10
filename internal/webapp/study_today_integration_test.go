//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func (s *studyHarness) grade(card domain.StudyProgress, grade string) {
	s.t.Helper()
	response := s.post("/study/grades", url.Values{"language": {"de"}, "progress": {card.ID}, "reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "grade": {grade}})
	require.Equal(s.t, http.StatusSeeOther, response.Code)
}

func (s *studyHarness) page() string {
	s.t.Helper()
	return getAs(s.t, s.h, "/de/study", s.cookies).Body.String()
}

func (s *studyHarness) today() domain.StudyToday {
	return domain.StudyFinishLine(s.progress(), s.clock.Now())
}

// berlinTime is a wall-clock time in the Study day's zone.
//
//nolint:unparam // the harness is shared by every Study test, whichever minute it needs
func berlinTime(t *testing.T, day, hour, minute int) time.Time {
	t.Helper()
	zone, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	return time.Date(2026, time.November, day, hour, minute, 0, 0, zone)
}

// introduce takes today's batch and answers every word Got it.
func (s *studyHarness) introduceAllGotIt() {
	s.t.Helper()
	require.Equal(s.t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	for range s.progress() {
		s.grade(s.currentCard(), "got-it")
	}
}

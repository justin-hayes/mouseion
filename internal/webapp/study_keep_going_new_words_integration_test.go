//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// declineNewWordBatch makes Today Done without introducing a word.
func (s *studyHarness) declineNewWordBatch() {
	s.t.Helper()
	s.page() // record the day's first offer
	response := s.post("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	require.Equal(s.t, http.StatusSeeOther, response.Code)
}

// unintroduced is the one word Keep going has introduced but not answered.
func (s *studyHarness) unintroduced() domain.StudyProgress {
	s.t.Helper()
	var found []domain.StudyProgress
	for _, item := range s.progress() {
		if domain.StudyNotYetIntroduced(item) {
			found = append(found, item)
		}
	}
	require.Len(s.t, found, 1)
	return found[0]
}

func TestStudyKeepGoingIntroducesANewWordOneAtATime(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.declineNewWordBatch()
	require.Empty(t, s.progress(), "declining introduces no word")
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: "2026-11-25", Offered: 1, Declined: 1}, s.ledger())

	page := s.keepGoingPage()
	assert.Contains(t, page, "New word", "a new word uses Today's introduction card")
	assert.Contains(t, page, "Already known", "an introduction offers Already known")
	introduced := s.unintroduced()
	assert.Equal(t, domain.StudyStateNew, introduced.Memory.State)
	assert.True(t, s.clock.Now().Equal(introduced.Memory.Due), "an introduction is due now")
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: "2026-11-25", Offered: 1, Declined: 1}, s.ledger(),
		"a Keep going introduction takes no batch slot")

	// Showing the answer re-reads the page; the introduction stays in Keep going.
	revealed := getAs(t, s.h, "/de/study/keep-going?answer=1&keep-going=1", s.cookies)
	require.Equal(t, http.StatusOK, revealed.Code)
	assert.Contains(t, revealed.Body.String(), "Already known")
	assert.NotContains(t, revealed.Body.String(), "data-study-answer hidden", "the answer is shown")

	// A reload of the plain address stays in Keep going and does not introduce
	// a second word: the one card is Keep going's until it is answered.
	again := getAs(t, s.h, "/de/study/keep-going", s.cookies)
	require.Equal(t, http.StatusOK, again.Code)
	assert.Contains(t, again.Body.String(), `name="progress" value="`+introduced.ID+`"`)
	assert.Len(t, s.progress(), 1)

	// Answering the introduction keeps the learner in Keep going; the next pull
	// introduces the next word.
	form := s.keepGoingForm(introduced)
	form.Set("grade", "got-it")
	answered := s.post("/study/grades", form)
	require.Equal(t, http.StatusSeeOther, answered.Code)
	assert.Contains(t, answered.Header().Get("Location"), "/de/study/keep-going", "an answered introduction stays in Keep going")
	assert.Contains(t, s.keepGoingPage(), "New word", "the next new word is introduced")
}

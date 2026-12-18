//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// answer posts an answer to the card and returns where it leads.
func (s *studyHarness) answer(path string, card domain.StudyProgress, form url.Values) string {
	s.t.Helper()
	form.Set("language", "de")
	form.Set("progress", card.ID)
	form.Set("reps", strconv.FormatInt(card.Memory.Reps, 10))
	if form.Get("material") == "" {
		form.Set("material", card.MaterialID)
	}
	s.withPlanFields(form, card)
	response := s.post(path, form)
	require.Equal(s.t, http.StatusSeeOther, response.Code)
	return response.Header().Get("Location")
}

func TestStudySessionServesPlannedNewWordsWithoutBatchProgressOrSummary(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.take()

	page := s.page()
	assert.NotContains(t, page, `aria-label="Primary navigation"`, "the card flow is the focus layout")
	assert.NotContains(t, page, `role="progressbar"`, "the batch progress is retired")
	assert.Contains(t, page, "New word")
	assert.Contains(t, page, `name="plan_kind"`)

	first := s.currentCard()
	assert.Equal(t, "/de/study", s.answer("/study/grades", first, url.Values{"grade": {"again"}}), "the card flow stays on Today")
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	assert.False(t, plan.Finished(), "Again leaves the entry active")

	second := s.currentCard()
	require.NotEqual(t, first.ID, second.ID, "the unanswered word comes before the repeat")
	assert.Equal(t, "/de/study", s.answer("/study/grades", second, url.Values{"grade": {"got-it"}}))
	assert.Contains(t, s.page(), "Show answer", "the pending repeat is served")
	assert.NotContains(t, s.page(), `id="study-summary"`, "the batch summary is retired")
	repeat := s.currentCard()
	require.Equal(t, first.ID, repeat.ID, "Continue serves the pending repeat")
	assert.Equal(t, "/study?finished=today&language=de", s.answer("/study/grades", repeat, url.Values{"grade": {"got-it"}}), "the final answer lands on the overview with today's completion")
	assert.Len(t, s.reviewLog(first.ID), 2, "the repeat is graded")
	stale := s.answer("/study/grades", second, url.Values{"grade": {"got-it"}})
	assert.Equal(t, "/de/study", stale, "a stale answer completes nothing")
}

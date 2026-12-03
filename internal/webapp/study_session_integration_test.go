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
	response := s.post(path, form)
	require.Equal(s.t, http.StatusSeeOther, response.Code)
	return response.Header().Get("Location")
}

func TestStudySessionShowsTheBatchProgressAndItsSummaryOnce(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared() // a batch of two words
	s.take()

	page := s.page()
	assert.NotContains(t, page, `aria-label="Primary navigation"`, "the card flow is the focus layout")
	assert.Contains(t, page, `aria-valuemax="2" aria-valuenow="0" aria-valuetext="Word 1 of 2"`, "one segment per word of the real batch")

	first := s.currentCard()
	assert.Equal(t, "/de/study", s.answer("/study/grades", first, url.Values{"grade": {"again"}}), "the batch is not done yet")
	assert.Contains(t, s.page(), `aria-valuemax="2" aria-valuenow="1" aria-valuetext="Word 2 of 2"`)

	second := s.currentCard()
	require.NotEqual(t, first.ID, second.ID, "the repeat of Again is not due yet")
	done := s.answer("/study/already-known", second, url.Values{})
	assert.Equal(t, "/de/study?batch=done", done, "the answer that completes the batch leads to its summary")

	summary := getAs(t, s.h, done, s.cookies).Body.String()
	assert.Contains(t, summary, `id="study-summary"`)
	assert.Contains(t, summary, "2 words added to your study")
	assert.Contains(t, summary, `<dt>Again</dt><dd>1</dd>`, "the first answer counts, not the repeat")
	assert.Contains(t, summary, `<dt>Got it</dt><dd>0</dd>`)
	assert.Contains(t, summary, `<dt>Already known</dt><dd>1</dd>`)
	assert.Contains(t, summary, "1 word comes back later today.")

	assert.NotContains(t, s.page(), `id="study-summary"`, "the summary is shown once, after the answer")
	stale := s.answer("/study/already-known", second, url.Values{})
	assert.Equal(t, "/de/study", stale, "a stale answer completes nothing")
}

func TestStudySessionDiscardingTheLastUnansweredWordEndsTheBatchWithItsSummary(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared() // a batch of two words
	s.take()

	first := s.currentCard()
	assert.Equal(t, "/de/study", s.answer("/study/grades", first, url.Values{"grade": {"got-it"}}))
	second := s.currentCard()
	location := s.answer("/study/discards", second, url.Values{"material": {second.MaterialID}})
	assert.Regexp(t, `^/de/study\?batch=done&discarded=[^&]+$`, location, "the discard completes the batch and keeps its Undo")

	summary := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, summary, "1 word added to your study", "the discarded word left the batch")
	assert.Contains(t, summary, `<dt>Got it</dt><dd>1</dd>`)
	assert.Contains(t, summary, `id="study-discarded-undo"`)
}

//go:build integration

package webapp

import (
	"net/http"
	"regexp"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var readingStudyTodayPattern = regexp.MustCompile(`(?s)<section id="study-today"[^>]*data-state="([^"]+)"[^>]*>(.*?)</section>`)

// readingStudyToday is the Study today panel Reading serves, or false when it
// serves none.
func (s *studyHarness) readingStudyToday() (state, panel string, ok bool) {
	s.t.Helper()
	response := getAs(s.t, s.h, "/reading", s.cookies)
	require.Equal(s.t, http.StatusOK, response.Code)
	match := readingStudyTodayPattern.FindStringSubmatch(response.Body.String())
	if match == nil {
		return "", "", false
	}
	return match[1], match[2], true
}

func TestReadingStudyTodayShowsTheRunsNextLanguage(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	seedProjectionCurrent(t, s.ctx, s.store, s.owner.ID, s.prepared().ID)
	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.seedWord("de", "de-due", "review", berlinTime(t, 26, 8, 0), nil)
	s.seedWord("de", "de-due-2", "review", berlinTime(t, 26, 8, 0), nil)

	state, panel, ok := s.readingStudyToday()
	require.True(t, ok)
	assert.Equal(t, "reviews-due", state)
	assert.Contains(t, panel, `<span class="study-today__count">2</span>`)
	assert.Contains(t, panel, "reviews due")
	assert.Contains(t, panel, `href="/de/study?run=1"`, "Start studying enters the language's Today in a run")

	// The panel names the same language the Study overview's card does.
	language, card, heroOK := s.overviewHero()
	require.True(t, heroOK)
	assert.Equal(t, "de", language)
	assert.Contains(t, card, `<span class="study-hero__count">2</span>`)

	// The language filter on Your books never changes the panel.
	filtered := getAs(t, s.h, "/reading?language=it", s.cookies)
	require.Equal(t, http.StatusOK, filtered.Code)
	assert.Contains(t, filtered.Body.String(), `data-state="reviews-due"`)
}

func TestReadingStudyTodayOffersNewWordsOnceReviewsAreDone(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	seedProjectionCurrent(t, s.ctx, s.store, s.owner.ID, s.prepared().ID)
	s.clock.Set(berlinTime(t, 26, 9, 0))

	state, panel, ok := s.readingStudyToday()
	require.True(t, ok)
	assert.Equal(t, "new-words", state)
	assert.Contains(t, panel, "Reviews are done for today. New words are waiting.")
	assert.Contains(t, panel, `href="/de/study?run=1"`)
}

func TestReadingStudyTodaySaysWhenNothingIsLeft(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	seedProjectionCurrent(t, s.ctx, s.store, s.owner.ID, s.prepared().ID)
	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.seedWord("de", "de-later", "review", berlinTime(t, 27, 8, 0), nil)
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusMaintaining, s.clock.Now()))

	state, panel, ok := s.readingStudyToday()
	require.True(t, ok)
	assert.Equal(t, "done", state)
	assert.Contains(t, panel, "Nothing is left to study today.")
	assert.NotContains(t, panel, "Start studying")
}

func TestReadingStudyTodayIsHiddenWithoutAnAcquiringOrMaintainingLanguage(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	seedProjectionCurrent(t, s.ctx, s.store, s.owner.ID, s.prepared().ID)
	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.seedWord("de", "de-due", "review", berlinTime(t, 26, 8, 0), nil)
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusPaused, s.clock.Now()))

	_, _, ok := s.readingStudyToday()
	assert.False(t, ok, "a Paused language never counts")
	page := getAs(t, s.h, "/reading", s.cookies)
	assert.NotContains(t, page.Body.String(), `aria-label="Today"`, "the aside renders only with a panel")
}

func TestReadingStudyTodayContinuesATakenBatch(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	seedProjectionCurrent(t, s.ctx, s.store, s.owner.ID, s.prepared().ID)
	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.take()

	state, panel, ok := s.readingStudyToday()
	require.True(t, ok)
	assert.Equal(t, "continue", state)
	assert.NotContains(t, panel, "study-today__figure", "a taken batch has no figure")
	assert.Contains(t, panel, `href="/de/study?run=1"`)
}

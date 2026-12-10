//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// idiomDueNextDay introduces the words and the Idiom, answers them Got it and
// moves to the next Study day, when every review is due.
func (s *studyHarness) idiomsDueNextDay() {
	s.t.Helper()
	s.preparedIdiom()
	s.clock.Set(berlinTime(s.t, 25, 22, 0))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(s.t, 26, 9, 0))
	require.Equal(s.t, 3, s.today().Remaining)
}

// idiomItem is the Idiom's progress.
func (s *studyHarness) idiomItem() domain.StudyProgress {
	s.t.Helper()
	item, ok := s.progressOfIdiom()
	require.True(s.t, ok, "the Idiom is in study")
	return item
}

// waitForNewIdiomMaterial prepares Study until the Idiom is moved onto material
// other than the one it was reported in.
func (s *studyHarness) waitForNewIdiomMaterial(oldMaterialID string) domain.StudyProgress {
	s.t.Helper()
	s.prepare("de")
	s.page()
	item := s.idiomItem()
	require.NotEqual(s.t, oldMaterialID, item.MaterialID, "the Idiom was not re-introduced")
	return item
}

func TestStudyUnsuitableContextRetiresAnIdiomsSentenceAndReintroducesItNextDay(t *testing.T) {
	t.Parallel()
	s, _ := idiomTodayHarness(t)
	s.idiomsDueNextDay()
	card := s.showIdiomCard()
	original := s.material(card.MaterialID)
	before := s.reviewLog(card.ID)

	response := s.report(card, "unsuitable_context", "not the idiom here")
	require.Equal(t, http.StatusSeeOther, response.Code)
	reports := s.unsuitableReports()
	require.Len(t, reports, 1)
	assert.True(t, reports[0].IsIdiom())
	assert.Equal(t, "not the idiom here", reports[0].Note, "the note is kept as evidence")
	reported := s.progressByID(card.ID)
	assert.False(t, reported.Held, "the report does not hold the Idiom")
	assert.Equal(t, card.Memory, reported.Memory)
	assert.Len(t, s.reviewLog(card.ID), len(before), "an ungraded report writes no review")
	assert.True(t, reported.Reintroducing)
	assert.Empty(t, s.openReports(), "it is not a Wrong-word report")

	replaced := s.waitForNewIdiomMaterial(card.MaterialID)
	replacement := s.material(replaced.MaterialID)
	assert.NotEqual(t, original.SentenceOrdinal, replacement.SentenceOrdinal, "another sentence")
	assert.Equal(t, card.Memory, replaced.Memory, "the progress is kept")
	assert.Equal(t, replacement.Gloss, replaced.LearnedMeaning)
	assert.Zero(t, s.today().Remaining, "the Idiom is not due again on the Study day it was reported")

	s.clock.Advance(24 * time.Hour)
	assert.Equal(t, 1, s.today().Remaining, "due at the start of the next Study day")
	assert.NotContains(t, s.page(), original.Sentence, "the retired sentence is never shown again")
	retired, err := s.store.ListRetiredStudyOccurrencesOfWord(s.ctx, s.owner.ID, card.StudyItem)
	require.NoError(t, err)
	assert.NotEmpty(t, retired, "the retirement is the Idiom's")
}

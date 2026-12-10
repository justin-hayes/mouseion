//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// answerPage is the Study page with the current card's answer shown.
func (s *studyHarness) answerPage() string {
	s.t.Helper()
	return getAs(s.t, s.h, "/de/study?answer=1", s.cookies).Body.String()
}

func TestStudyAnIdiomWaitingForNewMaterialStaysReviewableWhenTheSwitchIsTurnedOff(t *testing.T) {
	t.Parallel()
	s, on := idiomTodayHarness(t)
	s.idiomsDueNextDay()
	card := s.showIdiomCard()
	s.provider.answerIdioms("mit dem haus", idiomFailure)
	require.Equal(t, http.StatusSeeOther, s.report(card, "unsuitable_context", "").Code)
	s.page()
	require.True(t, s.progressByID(card.ID).Reintroducing, "the replacement is not prepared")
	s.clock.Advance(24 * time.Hour)

	on.Store(false)
	s.page()

	kept := s.progressByID(card.ID)
	t.Run("the Idiom is back on its last material", func(t *testing.T) {
		require.False(t, kept.Reintroducing)
		require.Equal(t, card.MaterialID, kept.MaterialID)
	})
	t.Run("its review is due and is graded", func(t *testing.T) {
		require.Equal(t, 1, s.today().Remaining)
		s.grade(s.showIdiomCard(), "got-it")
		require.Len(t, s.reviewLog(card.ID), 2)
	})
}

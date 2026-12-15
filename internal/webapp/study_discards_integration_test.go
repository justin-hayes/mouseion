//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// discardForm is the form a card's Discard control submits.
func (s *studyHarness) discardForm(card domain.StudyProgress) url.Values {
	return s.withPlanFields(url.Values{
		"language": {"de"}, "progress": {card.ID},
		"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "material": {card.MaterialID},
	}, card)
}

func (s *studyHarness) discards() []domain.StudyDiscard {
	s.t.Helper()
	discards, err := s.store.ListStudyDiscards(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	return discards
}

func TestStudyDiscardingANewWordLeavesTodayPlanAndIsNeverOfferedAgain(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	page := s.page()
	require.Len(t, s.dayPlan("de", domain.StudyDay(s.clock.Now())).Items, 2)

	// The introduction card offers Discard beside Report, naming the word and
	// its part of speech.
	card := s.currentCard()
	answerPage := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.Contains(t, answerPage, `id="study-discard"`)
	assert.Contains(t, answerPage, `<span>Never study <strong lang="de">`+lemmadisplay.Format("de", card.CanonicalLemma, card.UPOS)+"</strong> (noun)<span class=\"sr-only\"> everywhere</span>")
	assert.Contains(t, answerPage, `id="study-report"`, "beside Report, not in its place")

	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	stored := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	removed := planItemForLemma(t, stored, card.CanonicalLemma)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, removed.RemovedReason, "the Discarded entry leaves today's plan")
	assert.Equal(t, 1, stored.Remaining())
	assert.Empty(t, s.reviewLog(card.ID), "a discard is never a grade")
	discards := s.discards()
	require.Len(t, discards, 1)
	assert.Equal(t, card.StudyItem, discards[0].StudyItem)
	assert.Equal(t, card.MaterialID, discards[0].MaterialID)

	// A repeated tap is the same discard and writes nothing more.
	s.post("/study/discards", s.discardForm(card))
	assert.Len(t, s.discards(), 1)
	assert.Equal(t, 1, s.dayPlan("de", domain.StudyDay(s.clock.Now())).Remaining())

	// The next card is the other planned word.
	assert.NotEqual(t, card.ID, s.currentCard().ID)
	_ = page
}

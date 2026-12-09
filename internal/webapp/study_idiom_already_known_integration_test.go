//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An Idiom answered Already known enters study Mature, and a later lapse ends
// its maturity, as for a word (ADR 0136 §1, ADR 0137).
func TestStudyAlreadyKnownOnAnIdiomEntersItMatureUntilALapse(t *testing.T) {
	t.Parallel()
	s, _ := idiomTodayHarness(t)
	s.preparedIdiom()
	s.take()
	idiom, ok := s.progressOfIdiom()
	require.True(t, ok)

	assert.Equal(t, http.StatusSeeOther, s.post("/study/already-known", url.Values{
		"language": {"de"}, "progress": {idiom.ID}, "reps": {strconv.FormatInt(idiom.Memory.Reps, 10)},
	}).Code)

	known := s.progressByID(idiom.ID)
	assert.True(t, domain.IsStudyMature(known), "Mature at once")
	assert.Empty(t, s.reviewLog(idiom.ID), "never a grade")
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, idiom.StudyItem, events[0].StudyItem)

	// Its first review is a lapse: Again ends the maturity.
	s.clock.Advance(time.Duration(known.Memory.ScheduledDays+1) * 24 * time.Hour)
	card := s.currentCard()
	require.Equal(t, idiom.ID, card.ID)
	s.grade(card, "again")
	assert.False(t, domain.IsStudyMature(s.progressByID(idiom.ID)))
}

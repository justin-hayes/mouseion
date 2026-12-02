//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *studyHarness) undoDiscard(id string) string {
	s.t.Helper()
	response := s.post("/study/discards/"+id+"/undo", url.Values{"language": {"de"}})
	require.Equal(s.t, http.StatusSeeOther, response.Code)
	return response.Header().Get("Location")
}

func TestStudyUndoOfADiscardPutsTheNewWordBackIntoItsBatch(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.post("/study/batches/take", url.Values{"language": {"de"}})
	require.Len(t, s.progress(), 2)
	ledger := s.ledger()
	card := s.currentCard()
	reviews := len(s.reviewLog(card.ID))

	location := s.post("/study/discards", s.discardForm(card)).Header().Get("Location")
	discard := s.discards()[0]
	require.Len(t, s.progress(), 1)
	assert.Contains(t, location, "discarded="+discard.ID)

	// The next card offers Undo, naming the discarded item.
	shown := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, shown, `id="study-discarded-undo"`)
	assert.Contains(t, shown, "/study/discards/"+discard.ID+"/undo", "Undo is a form post")
	assert.Contains(t, shown, "Discarded "+lemmadisplay.Format("de", card.CanonicalLemma, card.UPOS)+" (noun) everywhere")
	assert.NotContains(t, getAs(t, s.h, "/de/study", s.cookies).Body.String(), `id="study-discarded"`, "the offer is only on the card after the discard")

	assert.Equal(t, "/de/study", s.undoDiscard(discard.ID))
	assert.Empty(t, s.discards(), "the discard is gone")
	var restored domain.StudyProgress
	for _, word := range s.progress() {
		if word.StudyItem == card.StudyItem {
			restored = word
		}
	}
	require.Equal(t, card.StudyItem, restored.StudyItem, "the word is back in study")
	assert.Equal(t, card.MaterialID, restored.MaterialID)
	assert.True(t, card.IntroducedAt.Equal(restored.IntroducedAt), "introduced %v, want %v", restored.IntroducedAt, card.IntroducedAt)
	assert.Len(t, s.progress(), 2, "the word is back in its batch")
	assert.Equal(t, ledger, s.ledger(), "the day's cap is untouched")
	assert.Len(t, s.reviewLog(restored.ID), reviews, "Undo writes no review-log row")
	assert.Equal(t, card.Memory, restored.Memory, "Undo never touches the schedule")
	assert.NotContains(t, getAs(t, s.h, location, s.cookies).Body.String(), `id="study-discarded"`, "the offer ends once taken")

	// A second tap changes nothing and is not an error.
	s.undoDiscard(discard.ID)
	assert.Len(t, s.progress(), 2)
}

func TestStudyUndoOfADiscardIsRefusedAfterAnotherStudyAction(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.post("/study/batches/take", url.Values{"language": {"de"}})
	card := s.currentCard()
	location := s.post("/study/discards", s.discardForm(card)).Header().Get("Location")
	discard := s.discards()[0]

	other := s.currentCard()
	s.grade(other, "got-it")
	assert.NotContains(t, getAs(t, s.h, location, s.cookies).Body.String(), `id="study-discarded"`, "the offer ended with the review")

	s.undoDiscard(discard.ID)
	assert.Len(t, s.discards(), 1, "the discard stands")
	for _, word := range s.progress() {
		assert.NotEqual(t, card.StudyItem, word.StudyItem, "the discarded word stays out")
	}
}

func TestStudyUndoOfADiscardIsTheLearnersOwn(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.post("/study/batches/take", url.Values{"language": {"de"}})
	s.post("/study/discards", s.discardForm(s.currentCard()))
	discard := s.discards()[0]

	s.undoDiscard("not-a-uuid")
	s.undoDiscard("00000000-0000-4000-8000-000000000001")
	assert.Len(t, s.discards(), 1)
	assert.Equal(t, discard.ID, s.discards()[0].ID)
}

//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyDiscardingAWordOnItsReviewHoldsItWithoutGrading(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	card := s.currentCard()
	logs := len(s.reviewLog(card.ID))

	// Discard is offered beside Report, once the answer is shown.
	question := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, question, `id="study-discard"`, "Discard is rendered hidden until Show answer, as Report is")
	assert.Contains(t, question, `<div class="study-session__actions" data-study-answer hidden>`)
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.Contains(t, page, `id="study-discard"`)
	assert.Contains(t, page, `<span>Never study <strong lang="de">`+lemmadisplay.Format("de", card.CanonicalLemma, card.UPOS)+"</strong> (noun)<span class=\"sr-only\"> everywhere</span>")
	assert.Contains(t, page, `id="study-report"`, "beside Report, not in its place")

	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	discards := s.discards()
	require.Len(t, discards, 1)
	assert.Equal(t, card.StudyItem, discards[0].StudyItem)
	assert.False(t, discards[0].RemovedProgress(), "a graded word keeps its Study progress")

	held := s.progressByID(card.ID)
	assert.True(t, held.Held)
	assert.Equal(t, card.Memory, held.Memory, "the schedule is untouched")
	assert.Equal(t, card.MaterialID, held.MaterialID)
	assert.Equal(t, card.LearnedMeaning, held.LearnedMeaning, "the Learned meaning is kept")
	assert.Len(t, s.reviewLog(card.ID), logs, "a discard is never a grade")

	// A held word is no longer due, in the finish line or the chip, and the
	// other word's card is next.
	s.assertChipMatchesToday(1, "a discarded word is not counted")
	assert.NotEqual(t, card.ID, s.currentCard().ID)
	s.post("/study/grades", url.Values{"language": {"de"}, "progress": {card.ID}, "reps": {"1"}, "grade": {"got-it"}})
	assert.Len(t, s.reviewLog(card.ID), logs, "a grade of the held word is ignored")

	// Days later the word is still not due, never overdue.
	s.clock.Set(berlinTime(t, 30, 9, 0))
	s.assertChipMatchesToday(1, "a held word never falls overdue")

	// A second tap is not a second discard.
	s.post("/study/discards", s.discardForm(card))
	assert.Len(t, s.discards(), 1)
}

func TestStudyRestoringADiscardedReviewWordMovesItsDueByTheTimeItWasHeld(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	discard := s.discards()[0]

	held := 30 * time.Hour
	s.clock.Set(discard.DiscardedAt.Add(held))
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards/"+discard.ID+"/restore", url.Values{"language": {"de"}}).Code)

	word := s.progressByID(card.ID)
	assert.False(t, word.Held)
	assert.True(t, card.Memory.Due.Add(held).Equal(word.Memory.Due), "due moved from %v by %v, got %v", card.Memory.Due, held, word.Memory.Due)
	unchanged, shifted := card.Memory, word.Memory
	unchanged.Due, shifted.Due = time.Time{}, time.Time{}
	assert.Equal(t, unchanged, shifted, "the FSRS state is otherwise unchanged")
}

func TestStudyUndoOfAReviewDiscardJustLiftsTheHold(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	discard := s.discards()[0]

	s.undoDiscard(discard.ID)
	assert.Empty(t, s.discards())
	word := s.progressByID(card.ID)
	assert.False(t, word.Held)
	assert.Equal(t, card.Memory, word.Memory, "Undo moves nothing")
	s.assertChipMatchesToday(2, "the word is due again")
}

func TestStudyHeldDiscardedWordsLeaveNoCardToDiscard(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	for range 2 {
		card := s.currentCard()
		require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	}
	assert.Zero(t, s.today().Remaining)
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.NotContains(t, page, `id="study-discard"`, "no card is due, so no Discard is offered")
	for _, word := range s.progress() {
		assert.True(t, word.Held)
	}
}

func TestStudyDiscardingAWordOnAReviewContextCardHoldsItAsUsual(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.introduceAllGotIt()
	word := s.makeMature("haus", 30)
	material := s.material(word.MaterialID)
	context := s.seedReviewContextAt(word, otherOccurrences(material.SentenceOrdinal)[0])
	s.makeReviewDue(word.ID)
	word = s.progressByID(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, card.Context)
	require.Equal(t, context.ID, card.Context.ID)

	// The page shows the Review context and offers Discard as on any card.
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.Contains(t, page, `name="context_id" value="`+context.ID+`"`)
	assert.Contains(t, page, `id="study-discard"`)
	logs := len(s.reviewLog(word.ID))

	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card.Progress)).Code)
	held := s.progressByID(word.ID)
	assert.True(t, held.Held)
	assert.Equal(t, word.Memory, held.Memory, "a discard is never a grade")
	assert.Equal(t, word.MaterialID, held.MaterialID)
	assert.Len(t, s.reviewLog(word.ID), logs)
	assert.Len(t, s.discards(), 1)
}

//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyDiscardingAnIdiomOnItsIntroductionLeavesItsMemberWordsAndIsNeverOfferedAgain(t *testing.T) {
	t.Parallel()
	s, _ := idiomTodayHarness(t)
	s.preparedIdiom()
	require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	card := s.showIdiomCard()
	haus := s.word("haus")
	require.Zero(t, card.Memory.Reps, "the Idiom is on its introduction card")

	// Discard is offered once the answer is shown, labelled with the headword.
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.Contains(t, page, `id="study-discard"`)
	assert.Contains(t, page, `<span>Never study <strong lang="de">mit dem haus</strong> (idiom)<span class="sr-only"> everywhere</span>`)
	assert.Contains(t, page, `id="study-report"`, "beside Report, not in its place")

	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	_, inStudy := s.progressOfIdiom()
	assert.False(t, inStudy, "an Idiom never graded leaves its batch")
	assert.Empty(t, s.reviewLog(card.ID), "a discard is never a grade")
	discards := s.discards()
	require.Len(t, discards, 1)
	assert.True(t, discards[0].IsIdiom())
	assert.Equal(t, card.StudyItem, discards[0].StudyItem)
	assert.False(t, s.progressByID(haus.ID).Held, "a member word is not discarded with it")

	// A repeated tap is the same discard.
	s.post("/study/discards", s.discardForm(card))
	assert.Len(t, s.discards(), 1)

	// Finish the day's cards; the next batch never offers the Idiom.
	for range 3 {
		if s.today().Remaining == 0 {
			break
		}
		s.grade(s.currentCard(), "got-it")
	}
	require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	_, inStudy = s.progressOfIdiom()
	assert.False(t, inStudy, "the discarded Idiom is not introduced again")
	// The Undo-less Restore on the Corpus page lists it by headword.
	corpus := getAs(t, s.h, "/de/corpus", s.cookies).Body.String()
	assert.Contains(t, corpus, "Restore mit dem haus (idiom)")
}

func TestStudyDiscardingAnIdiomOnItsReviewHoldsItAndRestoreMovesItsDue(t *testing.T) {
	t.Parallel()
	s, _ := idiomTodayHarness(t)
	s.idiomsDueNextDay()

	// Discarding a member word leaves the Idiom alone, and the reverse.
	var word domain.StudyProgress
	for word = s.currentCard(); word.IsIdiom(); word = s.currentCard() {
		s.grade(word, "got-it")
	}
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(word)).Code)
	assert.True(t, s.progressByID(word.ID).Held)
	idiom := s.idiomItem()
	assert.False(t, idiom.Held, "discarding a member word does not hold the Idiom")
	card := s.showIdiomCard()
	require.Equal(t, idiom.ID, card.ID)
	logs := len(s.reviewLog(card.ID))

	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.Contains(t, page, `<span>Never study <strong lang="de">mit dem haus</strong> (idiom)<span class="sr-only"> everywhere</span>`)

	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	var discard domain.StudyDiscard
	for _, d := range s.discards() {
		if d.IsIdiom() {
			discard = d
		}
	}
	require.True(t, discard.IsIdiom())
	assert.False(t, discard.RemovedProgress(), "a graded Idiom keeps its Study progress")
	held := s.progressByID(card.ID)
	assert.True(t, held.Held)
	assert.Equal(t, card.Memory, held.Memory)
	assert.Equal(t, card.MaterialID, held.MaterialID, "its material is untouched")
	assert.Len(t, s.reviewLog(card.ID), logs)

	// Restore resumes the Idiom, its due moved later by the time it was held;
	// the member word's own discard stands.
	hold := 30 * time.Hour
	s.clock.Set(discard.DiscardedAt.Add(hold))
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards/"+discard.ID+"/restore", url.Values{"language": {"de"}}).Code)
	restored := s.progressByID(card.ID)
	assert.False(t, restored.Held)
	assert.True(t, card.Memory.Due.Add(hold).Equal(restored.Memory.Due), "due moved from %v by %v, got %v", card.Memory.Due, hold, restored.Memory.Due)
	assert.True(t, s.progressByID(word.ID).Held, "the word's own discard stands")
}

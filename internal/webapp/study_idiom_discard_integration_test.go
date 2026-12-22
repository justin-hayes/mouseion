//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyDiscardingAnIdiomOnItsIntroductionLeavesItsMemberWordsAndIsNeverOfferedAgain(t *testing.T) {
	t.Parallel()
	s := idiomTodayHarness(t)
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
	corpus := getAs(t, s.h, "/de/corpus/held", s.cookies).Body.String()
	assert.Contains(t, corpus, "Restore mit dem haus (idiom)")
}

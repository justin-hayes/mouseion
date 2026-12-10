//go:build integration

package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// waitForRefresh prepares Study until haus has moved onto its refreshed
// material.
func (s *studyHarness) waitForRefresh(oldMaterialID string) domain.StudyProgress {
	s.t.Helper()
	s.prepare("de")
	s.page()
	word := s.word("haus")
	require.NotEqual(s.t, oldMaterialID, word.MaterialID, "the word still has its earlier material")
	return word
}

func TestStudyAnalysisUpdateThatMakesTheSentenceWholeRefreshesAWordInStudy(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.clock.Set(berlinTime(t, 25, 22))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(t, 26, 9))
	haus := s.word("haus")
	original := s.material(haus.MaterialID)
	require.True(t, domain.StudyCardIsDue(haus, s.clock.Now()), "the word is due before the Analysis update")
	s.provider.answerGloss(wholeSentence, "a house (gloss)")
	calls := s.provider.Calls()

	// An Analysis update makes the fragment whole without moving the token.
	newRun := s.republish(bookID)
	s.changeSentenceText(newRun, original.Sentence, wholeSentence)

	// Until its refresh is prepared the earlier card stays in use and the word
	// stays due.
	kept := s.word("haus")
	assert.Equal(t, haus.MaterialID, kept.MaterialID)
	assert.Equal(t, original.Sentence, s.material(kept.MaterialID).Sentence)
	assert.True(t, domain.StudyCardIsDue(kept, s.clock.Now()))
	assert.Equal(t, 2, s.today().Remaining)

	refreshed := s.waitForRefresh(haus.MaterialID)
	replacement := s.material(refreshed.MaterialID)
	assert.Equal(t, wholeSentence, replacement.Sentence, "the card shows the whole sentence from the same occurrence")
	assert.Equal(t, newRun, replacement.AnalysisRunID)
	assert.Equal(t, original.SentenceOrdinal+10, replacement.SentenceOrdinal, "the same occurrence moved with the new run")
	assert.Equal(t, replacement.Gloss, refreshed.LearnedMeaning, "the new Gloss is the Learned meaning")
	assert.False(t, refreshed.Reintroducing)
	assert.False(t, refreshed.Corrected(), "a refresh never shows the Corrected mark")
	assert.True(t, refreshed.CorrectedAt.IsZero())
	require.NotZero(t, refreshed.MeaningRefreshedAt, "the changed Gloss notes when the meaning changed")
	require.True(t, refreshed.MeaningChanged(), "the note is due on the next card")
	assert.Equal(t, haus.IntroducedAt, refreshed.IntroducedAt)
	assert.Equal(t, haus.Memory, refreshed.Memory, "the FSRS state and due time are unchanged")
	assert.Equal(t, calls+1, s.provider.Calls(), "only the changed sentence is prepared again")
	assert.Equal(t, 2, s.today().Remaining, "the word is still due")

	// Its next review shows the whole sentence and notes the changed meaning
	// until it is answered.
	for s.currentCard().ID != refreshed.ID {
		s.grade(s.currentCard(), "got-it")
	}
	page := s.page()
	assert.Contains(t, page, cardSentence(replacement))
	assert.Contains(t, page, `id="study-meaning-changed"`)
	assert.Contains(t, page, "Updated: this word")
	assert.Contains(t, page, "and so did its meaning.")
	assert.NotContains(t, page, original.Sentence, "the fragment is never shown again")
	assert.NotContains(t, page, "study-corrected")

	s.grade(refreshed, "got-it")
	answered := s.word("haus")
	assert.False(t, answered.MeaningChanged(), "answering clears the note")
	assert.NotZero(t, answered.MeaningRefreshedAt, "the meaning-refresh time is kept")
	assert.NotContains(t, s.page(), `id="study-meaning-changed"`)
}

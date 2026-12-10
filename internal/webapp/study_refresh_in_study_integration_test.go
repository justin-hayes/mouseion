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
	s.clock.Set(berlinTime(t, 25, 22, 0))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	haus := s.word("haus")
	original := s.material(haus.MaterialID)
	require.True(t, domain.StudyCardIsDue(haus, s.clock.Now()), "the word is due before the Analysis update")
	s.provider.answerGloss(wholeSentence, "a house (gloss)")
	calls := s.provider.Calls()

	// An Analysis update makes the fragment whole without moving the token.
	newRun := s.republish(bookID, "")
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

// showWordCard answers the due cards before the word until its card is shown.
func (s *studyHarness) showWordCard(word domain.StudyProgress) string {
	s.t.Helper()
	for s.currentCard().ID != word.ID {
		s.grade(s.currentCard(), "got-it")
	}
	return s.page()
}

func TestStudyExcludedOccurrenceStartsNoRefresh(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.clock.Set(berlinTime(t, 25, 22, 0))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	haus := s.word("haus")
	original := s.material(haus.MaterialID)

	// An Analysis update would change the sentence, but the learner then
	// excludes that occurrence: the correction flow owns it, never a refresh.
	const excludedWhole = "Gestern war Anna nicht mit dem haus zu Besuch."
	newRun := s.republish(bookID, "")
	s.changeSentenceAt(newRun, original.SentenceOrdinal+10, excludedWhole)
	s.decide(bookID, "haus", original.SentenceOrdinal+10, "exclude", "")
	sentences, err := s.store.ListStudyMaterialSentences(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.True(t, sentences[original.ID].Excluded, "planning sees the occurrence excluded")
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	refreshes, err := s.store.ListStudyRefreshes(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, refreshes, "an excluded occurrence starts no refresh")
}

func TestStudyRefreshStaleAfterAFurtherAnalysisUpdateIsRefreshedAgain(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.clock.Set(berlinTime(t, 25, 22, 0))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	haus := s.word("haus")
	original := s.material(haus.MaterialID)

	// One Analysis update changes the sentence; the refresh planning would
	// start is prepared before planning itself runs.
	firstRun := s.republish(bookID, "")
	s.changeSentenceAt(firstRun, original.SentenceOrdinal+10, wholeSentence)
	located, err := s.store.StudyOccurrenceLocator(s.ctx, s.owner.ID, original.Source())
	require.NoError(t, err)
	moved, err := s.store.StudyOccurrenceSentence(s.ctx, s.owner.ID, located)
	require.NoError(t, err)
	refresh, created, err := s.store.ReserveStudyRefresh(s.ctx, s.owner.ID, haus.StudyItem, haus.MaterialID, moved.Occurrence)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, s.store.RecordStudyMaterialReady(s.ctx, s.owner.ID, refresh, domain.StudyMaterialReadyContent{
		BookID: moved.Occurrence.BookID, AnalysisRunID: moved.Occurrence.AnalysisRunID, CorpusID: moved.Occurrence.CorpusID,
		SentenceOrdinal: moved.Occurrence.SentenceOrdinal, TokenOrdinal: moved.Occurrence.TokenOrdinal,
		Sentence: wholeSentence, TargetWord: "Haus", Gloss: original.Gloss, SentenceTranslation: wholeSentence,
		SentenceTranslationTargets: []string{"Haus"},
	}))

	// A further Analysis update changes the sentence again before completion.
	const wholeAgain = wholeSentence + " Und dann ging es weiter."
	secondRun := s.republish(bookID, "")
	s.changeSentenceText(secondRun, wholeSentence, wholeAgain)

	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))

	// The next planning completes the now-stale refresh and refreshes the word
	// again from the sentence it left current.
	s.prepare("de")
	s.page()
	refreshed := s.word("haus")
	require.NotEqual(t, haus.MaterialID, refreshed.MaterialID, "the word moved onto its second refresh")
	require.Equal(t, wholeAgain, s.material(refreshed.MaterialID).Sentence, "the second refresh uses the sentence the analysis left current")
	assert.Equal(t, original.Gloss, refreshed.LearnedMeaning, "the meanings agree")
	assert.False(t, refreshed.Corrected())
}

func TestStudyFailedRefreshLeavesTheEarlierCardAndIsNotRetriedOnTheSameEvidence(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.clock.Set(berlinTime(t, 25, 22, 0))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	haus := s.word("haus")
	original := s.material(haus.MaterialID)

	// The refresh's meaning cannot be defended.
	s.provider.omit(s.word("haus").CanonicalLemma, true)
	newRun := s.republish(bookID, "")
	s.changeSentenceText(newRun, original.Sentence, wholeSentence)
	s.page()
	s.prepare("de")
	kept := s.word("haus")
	assert.Equal(t, haus.MaterialID, kept.MaterialID, "the earlier card stays current")
	assert.False(t, kept.Reintroducing)
	assert.Equal(t, haus.Memory, kept.Memory)
	assert.Equal(t, haus.LearnedMeaning, kept.LearnedMeaning)

	calls := s.provider.Calls()
	for range 3 {
		s.page()
	}
	assert.Equal(t, calls, s.provider.Calls(), "the same evidence does not loop provider calls")
	assert.Equal(t, haus.MaterialID, s.word("haus").MaterialID)
	refreshes, err := s.store.ListStudyRefreshes(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, refreshes, 1)
	assert.Equal(t, domain.StudyMaterialUnpreparable, refreshes[0].State)

	// A later Analysis update changes the evidence, so the refresh is tried
	// again, and now succeeds.
	s.provider.omit(s.word("haus").CanonicalLemma, false)
	secondRun := s.republish(bookID, "")
	const wholeAgain = wholeSentence + " Und dann ging es weiter."
	s.changeSentenceText(secondRun, wholeSentence, wholeAgain)
	s.prepare("de")
	s.page()
	refreshed := s.word("haus")
	assert.Equal(t, wholeAgain, s.material(refreshed.MaterialID).Sentence)
	assert.False(t, refreshed.Corrected())
	assert.Equal(t, haus.Memory, refreshed.Memory)
}

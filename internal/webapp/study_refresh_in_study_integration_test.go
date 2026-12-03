//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// waitForRefresh opens Study until haus has moved onto its refreshed material.
func (s *studyHarness) waitForRefresh(oldMaterialID string) domain.StudyProgress {
	s.t.Helper()
	testutil.Eventually(s.t, 60*time.Second, "the word to be refreshed", func() (bool, string) {
		s.page()
		return s.word("haus").MaterialID != oldMaterialID, "the word still has its earlier material"
	})
	return s.word("haus")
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
	assert.Equal(t, haus.IntroducedAt, refreshed.IntroducedAt)
	assert.Equal(t, haus.Memory, refreshed.Memory, "the FSRS state and due time are unchanged")
	assert.Equal(t, calls+1, s.provider.Calls(), "only the changed sentence is prepared again")
	assert.Equal(t, 2, s.today().Remaining, "the word is still due")

	// Its next review shows the whole sentence.
	for s.currentCard().ID != refreshed.ID {
		s.grade(s.currentCard(), "got-it")
	}
	page := s.page()
	assert.Contains(t, page, cardSentence(replacement))
	assert.NotContains(t, page, original.Sentence, "the fragment is never shown again")
	assert.NotContains(t, page, "study-corrected")
}

// showWordCard answers the due cards before the word until its card is shown.
func (s *studyHarness) showWordCard(word domain.StudyProgress) string {
	s.t.Helper()
	for s.currentCard().ID != word.ID {
		s.grade(s.currentCard(), "got-it")
	}
	return s.page()
}

func TestStudyRefreshThatChangesTheLearnedMeaningNotesItUntilAnswered(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.clock.Set(berlinTime(t, 25, 22, 0))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	haus := s.word("haus")
	original := s.material(haus.MaterialID)
	s.provider.answerGloss(wholeSentence, "a house (gloss)")

	newRun := s.republish(bookID, "")
	s.changeSentenceText(newRun, original.Sentence, wholeSentence)
	refreshed := s.waitForRefresh(haus.MaterialID)
	require.NotZero(t, refreshed.MeaningRefreshedAt, "the changed Gloss notes when the meaning changed")
	assert.True(t, refreshed.MeaningChanged(), "the note is due on the next card")
	assert.False(t, refreshed.Corrected(), "a refresh never shows the Corrected mark")
	assert.True(t, refreshed.CorrectedAt.IsZero())

	page := s.showWordCard(refreshed)
	assert.Contains(t, page, `id="study-meaning-changed"`)
	assert.Contains(t, page, "Updated: this word")
	assert.Contains(t, page, "and so did its meaning.")
	assert.NotContains(t, page, `id="study-corrected"`, "the note is not the Corrected mark")

	s.grade(refreshed, "got-it")
	answered := s.word("haus")
	assert.False(t, answered.MeaningChanged(), "answering clears the note")
	assert.NotZero(t, answered.MeaningRefreshedAt, "the meaning-refresh time is kept")
	assert.NotContains(t, s.page(), `id="study-meaning-changed"`)
}

func TestStudyRefreshThatKeepsTheLearnedMeaningShowsNoNote(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.clock.Set(berlinTime(t, 25, 22, 0))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	haus := s.word("haus")
	original := s.material(haus.MaterialID)

	newRun := s.republish(bookID, "")
	s.changeSentenceText(newRun, original.Sentence, wholeSentence)
	refreshed := s.waitForRefresh(haus.MaterialID)
	assert.Equal(t, original.Gloss, refreshed.LearnedMeaning, "the meaning stayed the same")
	assert.True(t, refreshed.MeaningRefreshedAt.IsZero(), "an unchanged meaning sets no note time")
	assert.False(t, refreshed.MeaningChanged())
	page := s.showWordCard(refreshed)
	assert.Contains(t, page, cardSentence(s.material(refreshed.MaterialID)), "the whole sentence is shown")
	assert.NotContains(t, page, `id="study-meaning-changed"`)
	assert.NotContains(t, page, `id="study-corrected"`)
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
	testutil.Eventually(t, 60*time.Second, "the refresh to fail", func() (bool, string) {
		s.page()
		refreshes, err := s.store.ListStudyRefreshes(s.ctx, s.owner.ID, "de")
		require.NoError(t, err)
		return len(refreshes) == 1 && refreshes[0].State == domain.StudyMaterialUnpreparable, "the refresh has not failed yet"
	})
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
	testutil.Eventually(t, 60*time.Second, "the word to be refreshed", func() (bool, string) {
		s.page()
		return s.word("haus").MaterialID != haus.MaterialID, "the word still has its earlier material"
	})
	refreshed := s.word("haus")
	assert.Equal(t, wholeAgain, s.material(refreshed.MaterialID).Sentence)
	assert.False(t, refreshed.Corrected())
	assert.Equal(t, haus.Memory, refreshed.Memory)
}

func TestStudyOpenWrongWordReportHoldsTheWordAndStartsNoRefresh(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.twoReviewsDue()
	haus := s.word("haus")
	original := s.material(haus.MaterialID)
	require.Equal(t, http.StatusSeeOther, s.report(haus, "wrong_word", "").Code)
	require.True(t, s.word("haus").Held)
	calls := s.provider.Calls()

	// An Analysis update changes the held word's sentence and moves it to a new
	// run. The report still reconciles the word it was made against, and no
	// refresh overtakes it.
	newRun := s.republish(bookID, "")
	s.changeSentenceText(newRun, original.Sentence, wholeSentence)
	s.page()
	testutil.Eventually(t, 60*time.Second, "planning to settle", func() (bool, string) {
		return s.planJobs() == 0, "planning jobs remain"
	})

	held := s.word("haus")
	assert.True(t, held.Held)
	assert.Equal(t, haus.MaterialID, held.MaterialID, "the held word keeps the material the report names")
	assert.Equal(t, original.Sentence, s.material(held.MaterialID).Sentence)
	assert.Equal(t, calls, s.provider.Calls(), "no provider is asked for a held word")
	refreshes, err := s.store.ListStudyRefreshes(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, refreshes)
	reports := s.openReports()
	require.Len(t, reports, 1)
	assert.Equal(t, original.ID, reports[0].MaterialID, "the report still names the material it was made against")
}

func TestLatinStudyRefreshStillCitesADictionarySense(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{
		capabilities: readyLatin(),
		dictionary:   latinStudyLexicon{},
		evidence: func(store *persistence.PostgresStore) *study.SourceEvidence {
			return &study.SourceEvidence{Lexical: latinStudyLexicon{}, Translations: store, MaySend: func(string) error { return nil }}
		},
	})
	s.provider.citeLast = true
	book := s.seedBookIn("la", "gallic", testutil.CorpusWord{Lemma: latinStudyLemma, UPOS: "VERB", Occurrences: 1})
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/la/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, 60*time.Second, "Latin material to settle", func() (bool, string) {
		counts, err := s.store.CountStudyMaterial(s.ctx, s.owner.ID, "la")
		require.NoError(t, err)
		return s.planJobs() == 0 && counts.Ready == 1, "the Latin material is still preparing"
	})

	require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"la"}}).Code)
	progress, err := s.store.ListStudyProgress(s.ctx, s.owner.ID, "la")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	grade := s.post("/study/grades", url.Values{"language": {"la"}, "progress": {progress[0].ID}, "reps": {"0"}, "grade": {"got-it"}})
	require.Equal(t, http.StatusSeeOther, grade.Code)
	progress, err = s.store.ListStudyProgress(s.ctx, s.owner.ID, "la")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	word := progress[0]
	original, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, word.MaterialID)
	require.NoError(t, err)
	require.NotEmpty(t, original.Cited.SenseIDs, "the introducing material cites a sense")

	// An Analysis update gives the same occurrence a whole sentence that still
	// holds the word.
	whole := "Gallia est omnis divisa in partes tres, " + original.Sentence
	newRun := s.republishIn("la", book.ID, "")
	s.changeSentenceText(newRun, original.Sentence, whole)
	s.clock.Advance(24 * time.Hour)
	getAs(t, s.h, "/la/study", s.cookies)

	testutil.Eventually(t, 60*time.Second, "the Latin word to be refreshed", func() (bool, string) {
		getAs(t, s.h, "/la/study", s.cookies)
		progress, err := s.store.ListStudyProgress(s.ctx, s.owner.ID, "la")
		require.NoError(t, err)
		return len(progress) == 1 && progress[0].MaterialID != word.MaterialID, "the word still has its earlier material"
	})
	progress, err = s.store.ListStudyProgress(s.ctx, s.owner.ID, "la")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	refreshed := progress[0]
	replacement := s.material(refreshed.MaterialID)
	assert.Equal(t, whole, replacement.Sentence)
	assert.NotEmpty(t, replacement.Cited.SenseIDs, "a source-evidence refresh still cites a sense")
	assert.Equal(t, replacement.Cited, refreshed.LearnedCitations, "the new Gloss keeps its cited senses, entries and pin")
	assert.False(t, refreshed.Corrected())
	assert.Equal(t, word.Memory, refreshed.Memory)
}

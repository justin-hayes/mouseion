//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// makeRecognitionCardDue puts the word's recognition review in Today on a
// Mature schedule that stays Mature when it is graded Got it.
func (s *studyHarness) makeRecognitionCardDue(progressID string) {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `UPDATE study_progress SET due=$2, last_review=$3, stability=30, scheduled_days=30 WHERE owner_id=$1 AND id=$4`,
		s.owner.ID, s.clock.Now().Add(-time.Hour), s.clock.Now().Add(-48*time.Hour), progressID)
	require.NoError(s.t, err)
}

// productionChoices reads the learner's Production choices in a language.
func (s *studyHarness) productionChoices(language string) map[domain.StudyItem]domain.StudyProductionChoice {
	s.t.Helper()
	choices, err := s.store.ListStudyProductionChoices(s.ctx, s.owner.ID, language)
	require.NoError(s.t, err)
	return choices
}

// TestStudyProductionChoiceIncludeOverridesTheBand proves Practise producing on
// an out-of-band Mature word's recognition card stores include, returns the
// learner to the revealed card, changes nothing in Study progress or evidence,
// and makes Keep going serve the word's Production card.
func TestStudyProductionChoiceIncludeOverridesTheBand(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		zipf float64
	}{
		{"above the band", 5.0},
		{"below the band", 3.2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newProductionHarness(t)
			s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": {
				"haus": 4.2, "buch": 4.2, "maus": tc.zipf,
			}}))
			word := s.seedProductionWordFor("maus", "a mouse", "Here stands the mouse in the sentence.")
			s.makeRecognitionCardDue(word.ID)
			word = s.progressByID(word.ID)

			page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
			require.Contains(t, page, `id="study-practise-producing"`, "the out-of-band word offers Practise producing")
			require.Contains(t, page, `Practise producing <strong lang="de">Maus</strong> (noun)`)
			require.Contains(t, page, `<input type="hidden" name="choice" value="include">`)
			require.Contains(t, page, `<input type="hidden" name="source" value="recognition">`)

			studyBefore := s.progressByID(word.ID)
			logsBefore := s.reviewLog(word.ID)
			evidenceBefore, err := s.store.StudyEvidence(s.ctx, s.owner.ID, "de")
			require.NoError(t, err)

			response := s.post("/study/production/choices", url.Values{
				"language": {"de"}, "progress": {word.ID}, "choice": {"include"}, "source": {"recognition"},
			})
			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, "/de/study?answer=1", response.Header().Get("Location"), "the learner returns to the revealed card")
			assert.Equal(t, domain.StudyProductionInclude, s.productionChoices("de")[word.StudyItem])

			assert.Equal(t, studyBefore, s.progressByID(word.ID), "a choice changes no Study progress")
			assert.Equal(t, logsBefore, s.reviewLog(word.ID), "a choice writes no review-log row")
			_, hasProduction := s.productionProgress(word.ID)
			assert.False(t, hasProduction, "a choice writes no Production progress")
			evidenceAfter, err := s.store.StudyEvidence(s.ctx, s.owner.ID, "de")
			require.NoError(t, err)
			assert.Equal(t, evidenceBefore, evidenceAfter, "a choice changes no Study evidence")

			revealed := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
			assert.NotContains(t, revealed, `id="study-practise-producing"`, "a word that practises production offers no Practise control")

			s.grade(word, "got-it")
			keepGoing := s.keepGoingPage()
			require.Contains(t, keepGoing, `id="study-production-heading"`, "the included word gets a Production card")
			require.Contains(t, keepGoing, "Here stands the mouse in the sentence.")

			// The included out-of-band word's Production card grades through the
			// same eligibility rule, which include keeps eligible without frequency.
			graded := s.post("/study/production/grades", url.Values{
				"language": {"de"}, "progress": {word.ID}, "reps": {"0"}, "grade": {"got-it"},
				"context_kind": {"introducing"},
			})
			require.Equal(t, http.StatusSeeOther, graded.Code)
			production, ok := s.productionProgress(word.ID)
			require.True(t, ok, "the included word's Production card grades")
			assert.EqualValues(t, 1, production.Memory.Reps)
		})
	}
}

// TestStudyProductionChoiceIncludeBeforeMatureStartsOnceMature proves an
// included word that is not yet Mature gets no Production card until it is
// Mature, then gets one.
func TestStudyProductionChoiceIncludeBeforeMatureStartsOnceMature(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": {
		"haus": 4.2, "buch": 4.2, "maus": 3.2,
	}}))
	word := s.seedProductionWordFor("maus", "a mouse", "Here stands the mouse in the sentence.")
	_, err := s.store.Pool().Exec(s.ctx, `UPDATE study_progress SET state='review', scheduled_days=$2, due=$3, last_review=$4 WHERE owner_id=$1 AND id=$5`,
		s.owner.ID, domain.MatureDays-1, s.clock.Now().Add(-time.Hour), s.clock.Now().Add(-48*time.Hour), word.ID)
	require.NoError(t, err)
	word = s.progressByID(word.ID)
	require.False(t, domain.IsStudyMature(word))

	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, page, `id="study-practise-producing"`, "an immature word still offers Practise producing")
	response := s.post("/study/production/choices", url.Values{
		"language": {"de"}, "progress": {word.ID}, "choice": {"include"}, "source": {"recognition"},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, domain.StudyProductionInclude, s.productionChoices("de")[word.StudyItem])

	// Clear Today's recognition card without changing the immature schedule.
	_, err = s.store.Pool().Exec(s.ctx, `UPDATE study_progress SET due=$2 WHERE owner_id=$1 AND id=$3`,
		s.owner.ID, s.clock.Now().AddDate(0, 0, 10), word.ID)
	require.NoError(t, err)
	before := s.keepGoingPage()
	assert.NotContains(t, before, `id="study-production-heading"`, "an included immature word waits for Mature")

	s.makeMatureIn("de", "maus", 30)
	after := s.keepGoingPage()
	require.Contains(t, after, `id="study-production-heading"`, "once Mature the included word gets its Production card")
	require.Contains(t, after, "Here stands the mouse in the sentence.")
}

// TestStudyProductionChoiceIncludeMakesALatinWordPractiseProduction proves a
// language without frequency data gets Production cards only once the learner
// includes a word.
func TestStudyProductionChoiceIncludeMakesALatinWordPractiseProduction(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyLatin()})
	s.clock.Set(berlinTime(t, 25, 9))
	s.seedBookIn("la", "production", testutil.CorpusWord{Lemma: "dico", UPOS: "VERB", Occurrences: 1})
	word := s.seedProductionWordIn("la", "dico", "VERB", "to say", "Here says the word in the sentence.", nil)
	before := getAs(t, s.h, "/la/study/keep-going", s.cookies).Body.String()
	assert.Contains(t, before, "Nothing worth studying now", "a Latin word with no choice has no Production card")

	s.makeRecognitionCardDue(word.ID)
	word = s.progressByIDIn("la", word.ID)
	page := getAs(t, s.h, "/la/study?answer=1", s.cookies).Body.String()
	require.Contains(t, page, `id="study-practise-producing"`, "the Latin recognition card offers Practise producing")
	response := s.post("/study/production/choices", url.Values{
		"language": {"la"}, "progress": {word.ID}, "choice": {"include"}, "source": {"recognition"},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/la/study?answer=1", response.Header().Get("Location"))
	assert.Equal(t, domain.StudyProductionInclude, s.productionChoices("la")[word.StudyItem])

	graded := s.post("/study/grades", url.Values{
		"language": {"la"}, "progress": {word.ID},
		"reps": {strconv.FormatInt(word.Memory.Reps, 10)}, "grade": {"got-it"},
	})
	require.Equal(t, http.StatusSeeOther, graded.Code)
	after := getAs(t, s.h, "/la/study/keep-going", s.cookies).Body.String()
	require.Contains(t, after, `id="study-production-heading"`, "the included Latin word gets a Production card")
	require.Contains(t, after, "Here says the word in the sentence.")
}

// TestStudyProductionChoiceIsNotOfferedForAnIdiom proves an Idiom recognition
// card has no Practise producing control.
func TestStudyProductionChoiceIsNotOfferedForAnIdiom(t *testing.T) {
	t.Parallel()
	s := idiomTodayHarness(t)
	s.preparedIdiom()
	s.take()
	card := s.showIdiomCard()
	require.True(t, card.IsIdiom())
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.NotContains(t, page, `id="study-practise-producing"`, "an Idiom never offers Practise producing")
	assert.NotContains(t, page, `id="study-dont-practise-producing"`)
}

// TestStudyProductionChoiceIsNotOfferedForAWordThatPractisesProduction proves a
// recognition card of a word already practising production (here in the band)
// has no Practise producing control.
func TestStudyProductionChoiceIsNotOfferedForAWordThatPractisesProduction(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
	s.makeRecognitionCardDue(word.ID)

	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, page, `id="study-card-heading"`, "the in-band word's recognition card is shown")
	require.Contains(t, page, "Haus")
	assert.NotContains(t, page, `id="study-practise-producing"`, "a word that practises production offers no Practise control")
	assert.NotContains(t, page, `id="study-dont-practise-producing"`)
}

// TestStudyProductionChoiceKeepGoingFormReturnsToTheRevealedCard proves a Keep
// going recognition card's Practise producing returns to that revealed card,
// preserving the Keep going marker and card id.
func TestStudyProductionChoiceKeepGoingFormReturnsToTheRevealedCard(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": {
		"haus": 5.0,
	}}))
	word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
	// Make haus an Early review (Mature, not due) with a ready context, so Keep
	// going serves its recognition card.
	_, err := s.store.Pool().Exec(s.ctx, `UPDATE study_progress SET due=$2, last_review=$3, stability=5, scheduled_days=30 WHERE owner_id=$1 AND id=$4`,
		s.owner.ID, s.clock.Now().AddDate(0, 0, 5), s.clock.Now().AddDate(0, 0, -5), word.ID)
	require.NoError(t, err)
	occurrence := s.productionOccurrenceOf(t, "haus")
	require.NoError(t, s.store.RecordStudyReviewContext(s.ctx, s.owner.ID, domain.ReviewContextRecord{
		ProgressID: word.ID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: occurrence.BookID, AnalysisRunID: occurrence.RunID, CorpusID: occurrence.CorpusID,
		SentenceOrdinal: occurrence.SentenceOrdinal, TokenOrdinal: occurrence.TokenOrdinal,
		Sentence: occurrence.Sentence, TargetWord: occurrence.TargetWord, Gloss: "a house there",
		SentenceTranslation: "A house stands there.", SentenceTranslationTargets: []string{"house"}, RankingStep: 1,
	}))
	// Assert what the page shows now so the later redirect is meaningful.
	page := s.keepGoingPage()
	require.Contains(t, page, `id="study-practise-producing"`, "the Keep going recognition card offers Practise producing")

	form := url.Values{
		"language": {"de"}, "progress": {word.ID}, "choice": {"include"}, "source": {"recognition"}, "keep-going": {"1"},
	}
	response := s.post("/study/production/choices", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	assert.Equal(t, "/de/study/keep-going?answer=1&card="+word.ID+"&keep-going=1", location)
	revealed := getAs(t, s.h, location, s.cookies).Body.String()
	require.Contains(t, revealed, `id="study-card-heading"`, "the same recognition card is revealed")
	require.Contains(t, revealed, `<div class="study-card__back" data-study-answer>`, "the returned card shows its answer")
}

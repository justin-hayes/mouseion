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
	now := s.clock.Now()
	_, err := s.store.Pool().Exec(s.ctx, `UPDATE study_progress SET due=$2, last_review=$3, stability=30, scheduled_days=30 WHERE owner_id=$1 AND id=$4`,
		s.owner.ID, now.Add(-time.Hour), now.Add(-48*time.Hour), progressID)
	require.NoError(s.t, err)
	_, err = s.store.Pool().Exec(s.ctx, `DELETE FROM study_day_plan p USING study_progress sp
		WHERE p.owner_id=$1 AND p.study_day=$2 AND sp.owner_id=$1 AND sp.id=$3 AND p.language=sp.language`,
		s.owner.ID, domain.StudyDay(now), progressID)
	require.NoError(s.t, err)
}

// productionChoices reads the learner's Production choices in a language.
func (s *studyHarness) productionChoices(language string) map[domain.StudyItem]domain.StudyProductionChoice {
	s.t.Helper()
	choices, err := s.store.ListStudyProductionChoices(s.ctx, s.owner.ID, language)
	require.NoError(s.t, err)
	return choices
}

// seedProductionReviewProgress gives a word a Production review shape that
// Keep going serves, with its log row, so an exclude test can check the
// progress survives.
func (s *studyHarness) seedProductionReviewProgress(progressID string) {
	s.t.Helper()
	now := s.clock.Now()
	require.NoError(s.t, s.store.RecordStudyProductionGrade(s.ctx, s.owner.ID, domain.StudyProductionGradeRecord{
		ProgressID: progressID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now, StudyDay: domain.StudyDay(now),
		After: domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.AddDate(0, 0, 2), Stability: 2,
			Difficulty: 5, ScheduledDays: 1, Reps: 1, LastReview: now.AddDate(0, 0, -2),
		},
	}))
}

// TestStudyProductionChoiceExcludeStopsProductionCardsAndKeepsProgress proves
// Don't practise producing on a Production card stores exclude, stops the
// Production card, keeps Production progress and log, changes no Study
// progress, log or evidence, and that Practise producing on the word's
// recognition card includes it again with its Production progress resumed.
func TestStudyProductionChoiceExcludeStopsProductionCardsAndKeepsProgress(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	s.seedProductionReviewProgress(word.ID)
	productionBefore, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	logsBefore := s.productionLog(word.ID)
	require.Len(t, logsBefore, 1)
	studyBefore := s.progressByID(word.ID)
	studyLogsBefore := s.reviewLog(word.ID)
	evidenceBefore, err := s.store.StudyEvidence(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)

	page := s.keepGoingPage()
	require.Contains(t, page, `id="study-production-heading"`, "the in-band word gets a Production card")

	response := s.post("/study/production/choices", url.Values{
		"language": {"de"}, "progress": {word.ID}, "choice": {"exclude"},
		"source": {"production"}, "keep-going": {"1"},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
	parsed, token := locationToken(t, response.Header().Get("Location"))
	assert.Equal(t, "/de/study/keep-going", parsed.Path)
	require.NotEmpty(t, token)
	assert.Equal(t, domain.StudyProductionExclude, s.productionChoices("de")[word.StudyItem])

	production, ok := s.productionProgress(word.ID)
	require.True(t, ok, "exclude keeps Production progress")
	assert.Equal(t, productionBefore, production, "exclude changes no Production progress")
	assert.Equal(t, logsBefore, s.productionLog(word.ID), "exclude keeps the production log")
	assert.Equal(t, studyBefore, s.progressByID(word.ID), "exclude changes no Study progress")
	assert.Equal(t, studyLogsBefore, s.reviewLog(word.ID), "exclude writes no review log")
	evidenceAfter, err := s.store.StudyEvidence(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, evidenceBefore, evidenceAfter, "exclude changes no Study evidence")

	next := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	require.Contains(t, next, `id="study-production-choice-undo"`, "the next page offers Undo")
	require.Contains(t, next, "Stopped practising producing Haus (noun).")
	assert.NotContains(t, next, `id="study-production-heading"`, "the excluded word's Production card is not served")
	assert.NotContains(t, s.keepGoingPage(), `id="study-production-heading"`)

	// A grade for the excluded word's card is refused without logging it.
	grade := s.post("/study/production/grades", url.Values{
		"language": {"de"}, "progress": {word.ID}, "reps": {"1"}, "grade": {"got-it"},
		"context_kind": {"introducing"}, "keep-going": {"1"},
	})
	require.Equal(t, http.StatusSeeOther, grade.Code)
	assert.Len(t, s.productionLog(word.ID), 1, "an excluded word's Production card does not grade")

	// The recognition card of the excluded word offers Practise producing,
	// because the word no longer practises production.
	s.makeRecognitionCardDue(word.ID)
	recognition := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, recognition, `id="study-practise-producing"`)
	assert.NotContains(t, recognition, `id="study-dont-practise-producing"`)
	word = s.progressByID(word.ID)

	include := s.post("/study/production/choices", url.Values{
		"language": {"de"}, "progress": {word.ID}, "choice": {"include"}, "source": {"recognition"},
	})
	require.Equal(t, http.StatusSeeOther, include.Code)
	assert.Equal(t, "/de/study?answer=1", include.Header().Get("Location"))
	assert.Equal(t, domain.StudyProductionInclude, s.productionChoices("de")[word.StudyItem])

	s.grade(word, "got-it")
	keepGoing := s.keepGoingPage()
	require.Contains(t, keepGoing, `id="study-production-heading"`, "including the word resumes its Production card")
	require.Contains(t, keepGoing, "Here stands the house in the sentence.")
	resumed, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	assert.Equal(t, logsBefore, s.productionLog(word.ID), "the word's Production progress and log survived exclude and include")
	assert.Equal(t, productionBefore.Memory.Reps, resumed.Memory.Reps)
}

// TestStudyProductionChoiceExcludeUndoDeletesRowAndReturnsRevealed proves Undo
// after excluding an in-band word with no earlier choice deletes the row, and
// works from the revealed no-JS card (`?answer=1`).
func TestStudyProductionChoiceExcludeUndoDeletesRowAndReturnsRevealed(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	s.makeRecognitionCardDue(word.ID)
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, page, `id="study-dont-practise-producing"`)

	response := s.post("/study/production/choices", url.Values{
		"language": {"de"}, "progress": {word.ID}, "choice": {"exclude"}, "source": {"recognition"},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
	parsed, token := locationToken(t, response.Header().Get("Location"))
	assert.Equal(t, "1", parsed.Query().Get("answer"), "the exclusion returns to the revealed card without JavaScript")
	require.NotEmpty(t, token)
	assert.Equal(t, domain.StudyProductionExclude, s.productionChoices("de")[word.StudyItem])

	revealed := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	require.Contains(t, revealed, `<div class="study-card__back" data-study-answer>`, "the returned recognition card shows its answer")
	require.Contains(t, revealed, `id="study-production-choice-undo"`)
	require.Contains(t, revealed, `name="answer" value="1"`, "the Undo form keeps the revealed answer")

	undoForm := undoProductionChoiceForm(s.cookies[0].Value, token)
	undoForm.Set("answer", "1")
	undo := s.post("/study/production/choices/undo", undoForm)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, "/de/study?answer=1", undo.Header().Get("Location"))
	choices, err := s.store.ListStudyProductionChoices(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, choices, "Undo deletes the row when there was no earlier choice")
	assert.NotContains(t, getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String(), `id="study-production-choice-undo"`)
}

// TestStudyProductionChoiceExcludeUndoRestoresInclude proves Undo after
// excluding an included out-of-band word restores include.
func TestStudyProductionChoiceExcludeUndoRestoresInclude(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": {
		"haus": 4.2, "buch": 4.2, "maus": 3.2,
	}}))
	word := s.seedProductionWordFor("maus", "a mouse", "Here stands the mouse in the sentence.")
	s.makeRecognitionCardDue(word.ID)
	include := s.post("/study/production/choices", url.Values{
		"language": {"de"}, "progress": {word.ID}, "choice": {"include"}, "source": {"recognition"},
	})
	require.Equal(t, http.StatusSeeOther, include.Code)
	assert.Equal(t, domain.StudyProductionInclude, s.productionChoices("de")[word.StudyItem])

	exclude := s.post("/study/production/choices", url.Values{
		"language": {"de"}, "progress": {word.ID}, "choice": {"exclude"}, "source": {"recognition"},
	})
	require.Equal(t, http.StatusSeeOther, exclude.Code)
	_, token := locationToken(t, exclude.Header().Get("Location"))
	require.NotEmpty(t, token)
	assert.Equal(t, domain.StudyProductionExclude, s.productionChoices("de")[word.StudyItem])

	undo := s.post("/study/production/choices/undo", undoProductionChoiceForm(s.cookies[0].Value, token))
	require.Equal(t, http.StatusSeeOther, undo.Code)
	choices, err := s.store.ListStudyProductionChoices(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyProductionInclude, choices[word.StudyItem], "Undo restores the previous include")
}

// TestStudyProductionChoiceUndoReturnsToTheRenderedCard proves Undo after
// excluding a Production card on Keep going returns to the card rendered
// beneath the notice, with its answer state, both unrevealed and after a no-JS
// reveal, not to the restored Production card the selector would choose.
func TestStudyProductionChoiceUndoReturnsToTheRenderedCard(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	house := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
	s.seedProductionReviewProgress(house.ID)
	// Earlier half a minute ago: Keep going serves the Production card for it
	// and never its recognition card. The early review is the next card.
	_, err := s.store.Pool().Exec(s.ctx,
		`UPDATE study_progress SET last_review=$2 WHERE owner_id=$1 AND id=$3`,
		s.owner.ID, s.clock.Now().Add(-time.Minute), house.ID)
	require.NoError(t, err)
	other := s.seedEarlyReview("frueh", 5)
	// Far enough along that the Early review does not outscore the Production
	// review, as the fixture's out-of-band word is.
	_, err = s.store.Pool().Exec(s.ctx,
		`UPDATE study_progress SET stability=30, due=$2, last_review=$3, reps=6 WHERE owner_id=$1 AND id=$4`,
		s.owner.ID, s.clock.Now().AddDate(0, 0, 10), s.clock.Now().AddDate(0, 0, -10), other.ID)
	require.NoError(t, err)
	require.Contains(t, s.keepGoingPage(), `id="study-production-heading"`, "the in-band word's Production card is served first")

	exclude := func() (string, string) {
		response := s.post("/study/production/choices", url.Values{
			"language": {"de"}, "progress": {house.ID}, "choice": {"exclude"},
			"source": {"production"}, "keep-going": {"1"},
		})
		require.Equal(t, http.StatusSeeOther, response.Code)
		parsed, token := locationToken(t, response.Header().Get("Location"))
		assert.Equal(t, "/de/study/keep-going", parsed.Path)
		require.NotEmpty(t, token)
		return response.Header().Get("Location"), token
	}

	location, token := exclude()
	next := getAs(t, s.h, location, s.cookies).Body.String()
	require.Contains(t, next, `id="study-card-heading"`, "the next card is rendered beneath the notice")
	require.NotContains(t, next, `id="study-production-heading"`)
	require.Contains(t, next, `name="progress" value="`+other.ID+`"`)
	require.Contains(t, next, `id="study-production-choice-undo"`)
	require.Contains(t, next, `name="card" value="`+other.ID+`"`, "the Undo form keeps the rendered card")
	require.Contains(t, next, `name="answer" value="" data-study-undo-answer`, "the Undo form keeps the rendered answer state")

	// Undo returns to the rendered recognition card, not the restored
	// Production card the selector would now choose.
	undoForm := undoProductionChoiceForm(s.cookies[0].Value, token)
	undoForm.Set("keep-going", "1")
	undoForm.Set("card", other.ID)
	undo := s.post("/study/production/choices/undo", undoForm)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	undoLocation := undo.Header().Get("Location")
	parsed, err := url.Parse(undoLocation)
	require.NoError(t, err)
	assert.Equal(t, "/de/study/keep-going", parsed.Path)
	assert.Equal(t, other.ID, parsed.Query().Get("card"))
	assert.Empty(t, parsed.Query().Get("answer"))
	returned := getAs(t, s.h, undoLocation, s.cookies).Body.String()
	require.Contains(t, returned, `id="study-card-heading"`)
	assert.NotContains(t, returned, `id="study-production-heading"`, "Undo does not replace the rendered card with the restored Production card")
	require.Contains(t, returned, `name="progress" value="`+other.ID+`"`)
	assert.NotContains(t, returned, `id="study-production-choice-undo"`)

	// Exclude again and reveal the rendered card without JavaScript; Undo keeps
	// the revealed answer as well as the card.
	_, token = exclude()
	revealedURL := "/de/study/keep-going?answer=1&keep-going=1&card=" + url.QueryEscape(other.ID) +
		"&" + studyProductionChoiceUndoParam + "=" + url.QueryEscape(token)
	revealed := getAs(t, s.h, revealedURL, s.cookies).Body.String()
	require.Contains(t, revealed, `id="study-production-choice-undo"`)
	require.Contains(t, revealed, `name="answer" value="1" data-study-undo-answer`, "the Undo form keeps the revealed answer")
	require.Contains(t, revealed, `name="card" value="`+other.ID+`"`)
	require.NotContains(t, revealed, `<div class="study-card__back" data-study-answer hidden>`, "the no-JS reveal shows the answer")
	undoForm = undoProductionChoiceForm(s.cookies[0].Value, token)
	undoForm.Set("keep-going", "1")
	undoForm.Set("card", other.ID)
	undoForm.Set("answer", "1")
	undo = s.post("/study/production/choices/undo", undoForm)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	parsed, err = url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, other.ID, parsed.Query().Get("card"))
	assert.Equal(t, "1", parsed.Query().Get("answer"))
	returned = getAs(t, s.h, undo.Header().Get("Location"), s.cookies).Body.String()
	require.NotContains(t, returned, `<div class="study-card__back" data-study-answer hidden>`, "Undo returns to the revealed card")
	require.Contains(t, returned, `name="progress" value="`+other.ID+`"`)
}

// TestStudyProductionChoiceUndoClosesAfterAStudyAction proves another Study
// action closes the Production choice undo offer.
func TestStudyProductionChoiceUndoClosesAfterAStudyAction(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	s.makeRecognitionCardDue(word.ID)
	response := s.post("/study/production/choices", url.Values{
		"language": {"de"}, "progress": {word.ID}, "choice": {"exclude"}, "source": {"recognition"},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	_, token := locationToken(t, location)
	require.NotEmpty(t, token)

	s.grade(s.progressByID(word.ID), "got-it")
	page := getAs(t, s.h, location, s.cookies).Body.String()
	assert.NotContains(t, page, `id="study-production-choice-undo"`, "another Study action ends the undo offer")
	undo := s.post("/study/production/choices/undo", undoProductionChoiceForm(s.cookies[0].Value, token))
	require.Equal(t, http.StatusSeeOther, undo.Code)
	choices, err := s.store.ListStudyProductionChoices(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyProductionExclude, choices[word.StudyItem], "a closed undo leaves the exclude standing")
}

// TestStudyProductionChoiceIncludesOutOfBandWord proves the recognition card
// of an out-of-band word offers Practise producing, not Don't practise
// producing, until it is included.
func TestStudyProductionChoiceOffersPractiseForOutOfBandBeforeInclude(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": {
		"haus": 4.2, "buch": 4.2, "maus": 3.2,
	}}))
	word := s.seedProductionWordFor("maus", "a mouse", "Here stands the mouse in the sentence.")
	s.makeRecognitionCardDue(word.ID)
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, page, `id="study-practise-producing"`)
	assert.NotContains(t, page, `id="study-dont-practise-producing"`)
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
			assert.Contains(t, revealed, `id="study-dont-practise-producing"`, "an included word offers Don't practise producing")
			assert.Contains(t, revealed, `Don't practise producing <strong lang="de">Maus</strong> (noun)`)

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
	assert.NotContains(t, page, `id="study-dont-practise-producing"`, "an immature word does not yet practise production")
	response := s.post("/study/production/choices", url.Values{
		"language": {"de"}, "progress": {word.ID}, "choice": {"include"}, "source": {"recognition"},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, domain.StudyProductionInclude, s.productionChoices("de")[word.StudyItem])

	// Clear Today's recognition card without changing the immature schedule.
	_, err = s.store.Pool().Exec(s.ctx, `UPDATE study_progress SET due=$2 WHERE owner_id=$1 AND id=$3`,
		s.owner.ID, s.clock.Now().AddDate(0, 0, 10), word.ID)
	require.NoError(t, err)
	s.clearTodayPlan("de")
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

// TestStudyProductionChoiceOffersExcludeForAWordThatPractisesProduction proves
// a recognition card of a word already practising production (here in the
// band) offers Don't practise producing and no Practise control.
func TestStudyProductionChoiceOffersExcludeForAWordThatPractisesProduction(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
	s.makeRecognitionCardDue(word.ID)

	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, page, `id="study-card-heading"`, "the in-band word's recognition card is shown")
	require.Contains(t, page, "Haus")
	assert.NotContains(t, page, `id="study-practise-producing"`, "a word that practises production offers no Practise control")
	require.Contains(t, page, `id="study-dont-practise-producing"`, "a word that practises production offers Don't practise producing")
	assert.Contains(t, page, `Don't practise producing <strong lang="de">Haus</strong> (noun)`)
	assert.Contains(t, page, `<input type="hidden" name="choice" value="exclude">`)
	assert.Contains(t, page, `<input type="hidden" name="source" value="recognition">`)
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

//go:build integration

package webapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dayPlan returns the learner's stored plan for a language and Study day.
func (s *studyHarness) dayPlan(language, studyDay string) domain.StudyDayPlan {
	s.t.Helper()
	plan, err := s.store.GetStudyDayPlan(s.ctx, s.owner.ID, language, studyDay)
	require.NoError(s.t, err)
	return plan
}

var pageProgressPattern = regexp.MustCompile(`name="progress" value="([^"]+)"`)

// pageProgressID is the card the page serves now.
func pageProgressID(t *testing.T, page string) string {
	t.Helper()
	match := pageProgressPattern.FindStringSubmatch(page)
	require.NotNil(t, match, "the page renders a card's progress field")
	return match[1]
}

// gradePlanCard grades Got it on the card the Today page shows, using the form
// fields it rendered (including its daily-plan markers), and returns the response.
func (s *studyHarness) gradePlanCard(page string) *httptest.ResponseRecorder {
	s.t.Helper()
	return s.gradePlanCardAs(page, "got-it")
}

// gradePlanCardAs grades the card the Today page shows with the given grade,
// using the form fields it rendered (including its daily-plan markers).
func (s *studyHarness) gradePlanCardAs(page, grade string) *httptest.ResponseRecorder {
	s.t.Helper()
	form := url.Values{"grade": {grade}}
	hidden := regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"`).FindAllStringSubmatch(page, -1)
	for _, match := range hidden {
		if _, set := form[match[1]]; !set && match[1] != "grade" {
			form.Set(match[1], match[2])
		}
	}
	if form.Get("progress") == "" {
		form.Set("progress", pageProgressID(s.t, page))
	}
	return s.post("/study/grades", form)
}

func TestStudyDayRolloverMakesPlansForEveryServedTarget(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedMatureWord("de", "haus")
	s.seedBookIn("de", "german-book", testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 1})
	s.seedMatureWord("it", "casa")
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusMaintaining, s.clock.Now()))
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "it", domain.StudyStatusPaused, s.clock.Now()))
	s.seedBookIn("fr", "french-book", testutil.CorpusWord{Lemma: "maison", UPOS: "NOUN", Occurrences: 1})
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "fr", domain.StudyStatusMaintaining, s.clock.Now()))

	require.NoError(t, s.planner.PlanDayRollover(s.ctx))

	studyDay := domain.StudyDay(s.clock.Now())
	for language, wantItems := range map[string]int{"de": 1, "it": 1, "fr": 0} {
		plan := s.dayPlan(language, studyDay)
		assert.Equal(t, studyDay, plan.StudyDay)
		assert.Equal(t, language, plan.Language)
		assert.Len(t, plan.Items, wantItems, "%s plan entries", language)
		assert.True(t, plan.StartedAt.IsZero(), "rollover makes the plan without starting the session")
	}
	assert.Equal(t, "haus", s.dayPlan("de", studyDay).Items[0].Item.CanonicalLemma)
	// Both a Book and progress name German: the target is deduplicated and one
	// plan exists.
	var plans int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_day_plan WHERE owner_id=$1 AND language='de' AND study_day=$2`, s.owner.ID, studyDay).Scan(&plans))
	assert.Equal(t, 1, plans)
}

func TestStudyPageMakesADailyPlanOnDemandOnce(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	studyDay := domain.StudyDay(s.clock.Now())
	_, err := s.store.GetStudyDayPlan(s.ctx, s.owner.ID, "de", studyDay)
	require.ErrorIs(t, err, domain.ErrNotFound, "no plan exists before a Study page opens")

	page := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	plan := s.dayPlan("de", studyDay)
	require.Len(t, plan.Items, 2)
	assert.Equal(t, studyDay, plan.StudyDay)
	assert.True(t, s.clock.Now().Equal(plan.StartedAt), "serving the first card starts the plan")
	assert.True(t, s.clock.Now().Equal(plan.Items[0].ShownAt), "serving the current entry marks it shown")
	assert.True(t, plan.Items[1].ShownAt.IsZero())
	assert.Contains(t, page.Body.String(), "2 reviews left today.")

	s.clock.Advance(time.Minute)
	second := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, second.Code)
	again := s.dayPlan("de", studyDay)
	assert.Equal(t, plan.ID, again.ID, "a second call returns the same plan")
	assert.Len(t, again.Items, 2, "a second call adds no entries")
	assert.True(t, plan.StartedAt.Equal(again.StartedAt))
	assert.True(t, plan.Items[0].ShownAt.Equal(again.Items[0].ShownAt))

	// A report or evidence page also makes it when it is missing.
	for _, path := range []string{"/de/study/reports", "/de/study/evidence"} {
		t.Run(path, func(t *testing.T) {
			h := newStudyHarness(t)
			h.seedWord("de", "haus", h.clock.Now().Add(-time.Hour))
			response := getAs(t, h.h, path, h.cookies)
			require.Equal(t, http.StatusOK, response.Code)
			plan, err := h.store.GetStudyDayPlan(h.ctx, h.owner.ID, "de", domain.StudyDay(h.clock.Now()))
			require.NoError(t, err)
			require.Len(t, plan.Items, 1)
			assert.True(t, plan.StartedAt.IsZero(), "a passive page makes the plan without starting it")
			assert.True(t, plan.Items[0].ShownAt.IsZero())
		})
	}

	t.Run("a retired Checklist address redirects to Study and makes no plan", func(t *testing.T) {
		for _, path := range []string{"/de/study/checklist", "/de/study/checklist/most-common"} {
			h := newStudyHarness(t)
			h.seedWord("de", "haus", h.clock.Now().Add(-time.Hour))
			response := getAs(t, h.h, path, h.cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, path)
			assert.Equal(t, "/de/study", response.Header().Get("Location"), path)
			_, err := h.store.GetStudyDayPlan(h.ctx, h.owner.ID, "de", domain.StudyDay(h.clock.Now()))
			require.ErrorIs(t, err, domain.ErrNotFound, "a retired address records nothing: %s", path)
		}
	})
}

// setReviewDue moves a word in study onto a day-scale review due at due, last
// answered at last, so it is due in the Study day containing due.
func (s *studyHarness) setReviewDue(lemma string, due, last time.Time) {
	s.t.Helper()
	s.exec(`UPDATE study_progress SET state='review', due=$2, last_review=$3, scheduled_days=1, stability=5, difficulty=5, reps=1, lapses=0
		WHERE owner_id=$1 AND language='de' AND canonical_lemma=$4`, s.owner.ID, due, last, lemma)
}

// clearTodayPlan removes the learner's German plan for the current Study day,
// so a test that moves a review's schedule after an earlier page made the plan
// can let the next page plan it among the day's due set. It is a test adapter
// for tests that predate daily plans.
func (s *studyHarness) clearTodayPlan() {
	s.t.Helper()
	s.clearTodayPlanFor("de")
}

// clearTodayPlanFor removes the learner's plan for one language and the current
// Study day, so a test can let the next page make it from current material.
func (s *studyHarness) clearTodayPlanFor(language string) {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx,
		`DELETE FROM study_day_plan WHERE owner_id=$1 AND language=$2 AND study_day=$3`,
		s.owner.ID, language, domain.StudyDay(s.clock.Now()))
	require.NoError(s.t, err)
}

func TestStudyTodayServesReviewsFromPlanAndStaysFinished(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "neu", UPOS: "NOUN", Occurrences: 1})
	opened := getAs(t, s.h, "/de/study", s.cookies)
	require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, opened.Code)
	s.prepare("de")
	s.clearTodayPlan()
	s.take()
	s.clock.Set(time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC))
	s.setReviewDue("haus", time.Date(2026, 11, 26, 5, 0, 0, 0, time.UTC), time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC))
	s.setReviewDue("buch", time.Date(2026, 11, 26, 6, 0, 0, 0, time.UTC), time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC))
	s.setReviewDue("neu", time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC), time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC))
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	studyDay := "2026-11-26"
	plan := s.dayPlan("de", studyDay)
	require.Len(t, plan.Items, 2)
	assert.Equal(t, []string{"haus", "buch"}, []string{plan.Items[0].Item.CanonicalLemma, plan.Items[1].Item.CanonicalLemma}, "due order decides")

	// A review that becomes due today after the plan was made is never added or
	// served, even though it is now the most overdue.
	s.setReviewDue("neu", time.Date(2026, 11, 26, 4, 30, 0, 0, time.UTC), time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC))
	first := s.gradePlanCard(page)
	require.Equal(t, http.StatusSeeOther, first.Code)
	plan = s.dayPlan("de", studyDay)
	assert.Equal(t, 1, plan.AnswerCount)
	assert.False(t, plan.Items[0].CompletedAt.IsZero())
	assert.True(t, plan.Items[1].CompletedAt.IsZero())

	next := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Equal(t, s.progressByLemma("buch").ID, pageProgressID(t, next), "the plan's next entry is served, not the off-plan review")
	second := s.gradePlanCard(next)
	require.Equal(t, http.StatusSeeOther, second.Code)
	assert.Equal(t, "/study?finished=today&language=de", second.Header().Get("Location"), "the final grade lands on the overview with today's completion")
	plan = s.dayPlan("de", studyDay)
	assert.Equal(t, 2, plan.AnswerCount)
	assert.Len(t, plan.Items, 2, "no off-plan review joins the plan")
	assert.False(t, plan.Items[1].CompletedAt.IsZero())
	assert.True(t, plan.Finished())

	finished := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusSeeOther, finished.Code, "Today with nothing left returns to the overview")
	assert.Equal(t, "/study", finished.Header().Get("Location"), "reopening a finished Today is silent")
	assert.True(t, s.dayPlan("de", studyDay).Finished(), "Today stays finished")
	assert.Empty(t, s.reviewLog(s.progressByLemma("neu").ID), "the off-plan review is not graded")
	// The old post-Done address redirects to Today and starts nothing else.
	old := getAs(t, s.h, "/de/study/keep-going", s.cookies)
	assert.Equal(t, http.StatusSeeOther, old.Code)
	assert.Equal(t, "/de/study", old.Header().Get("Location"))
}

func TestStudyOverviewMakesPlansForEveryServedRow(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedMatureWord("de", "haus")
	s.seedMatureWord("it", "casa")
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "it", domain.StudyStatusPaused, s.clock.Now()))
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/study", s.cookies).Code)
	studyDay := domain.StudyDay(s.clock.Now())
	for _, language := range []string{"de", "it"} {
		plan := s.dayPlan(language, studyDay)
		assert.Len(t, plan.Items, 1, "%s plan has its due review", language)
		assert.True(t, plan.StartedAt.IsZero(), "the overview does not start the session")
		assert.True(t, plan.Items[0].ShownAt.IsZero())
	}
}

func TestStudyDayRolloverQueuesReviewContextsForPlannedReviews(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	s.seedMatureWord("de", "haus")
	s.seedMatureWord("it", "casa")
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	assert.Equal(t, 2, s.reviewContextJobs(), "one context job for each active planned review")
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	assert.Equal(t, 2, s.reviewContextJobs(), "a second rollover queues no duplicate")
}

func TestStudySessionCrossingTheStudyDayContinuesFromTheNewPlan(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.take()
	s.setReviewDue("haus", time.Date(2026, 11, 26, 6, 30, 0, 0, time.UTC), time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC))
	s.setReviewDue("buch", time.Date(2026, 11, 26, 7, 30, 0, 0, time.UTC), time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC))
	// 04:59 Europe/Berlin on 27 November is still the 26 November Study day.
	s.clock.Set(time.Date(2026, 11, 27, 3, 59, 0, 0, time.UTC))
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	oldDay := s.dayPlan("de", "2026-11-26")
	require.Len(t, oldDay.Items, 2)
	served := pageProgressID(t, page)
	require.Equal(t, s.progressByLemma("haus").ID, served)
	assert.Contains(t, page, `name="plan_kind"`)

	s.clock.Set(time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)) // 05:00 Berlin
	grade := s.gradePlanCard(page)
	require.Equal(t, http.StatusSeeOther, grade.Code)

	oldAfter := s.dayPlan("de", "2026-11-26")
	assert.Equal(t, 0, oldAfter.AnswerCount, "the old form never updates yesterday's counter")
	assert.True(t, oldAfter.Items[0].CompletedAt.IsZero(), "nor yesterday's entry")
	newDay := s.dayPlan("de", "2026-11-27")
	require.Len(t, newDay.Items, 2)
	assert.Equal(t, 1, newDay.AnswerCount)
	require.NotNil(t, newDay.Items[0].CompletedAt)
	assert.Equal(t, "haus", newDay.Items[0].Item.CanonicalLemma)
	assert.True(t, newDay.Items[1].CompletedAt.IsZero())

	next := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Equal(t, s.progressByLemma("buch").ID, pageProgressID(t, next), "the next card comes from the new day's plan")

	// A stale re-post of the old day form redirects to today's card without
	// recording anything on either day or inserting a plan entry.
	hausLogs := len(s.reviewLog(s.progressByLemma("haus").ID))
	repost := s.gradePlanCard(page)
	require.Equal(t, http.StatusSeeOther, repost.Code)
	assert.Equal(t, 0, s.dayPlan("de", "2026-11-26").AnswerCount)
	assert.Equal(t, 1, s.dayPlan("de", "2026-11-27").AnswerCount)
	assert.Len(t, s.reviewLog(s.progressByLemma("haus").ID), hausLogs)
	assert.Len(t, s.dayPlan("de", "2026-11-27").Items, 2)
}

func TestStudyAnswerAfterARefreshCountsForTheCardShown(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.clock.Set(berlinTime(t, 25, 22))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(t, 26, 9))
	page := s.page()
	word := s.progressByLemma("haus")
	require.Equal(t, word.ID, pageProgressID(t, page))
	form := url.Values{}
	for key, value := range hiddenInputs(page) {
		form.Set(key, value)
	}
	form.Set("grade", "got-it")
	shownMaterial := form.Get("material")
	require.NotEmpty(t, shownMaterial)
	original := s.material(shownMaterial)

	// An Analysis update changes the word's sentence while its card is on
	// screen; preparation refreshes the word's material.
	s.provider.answerGloss(wholeSentence, "a house (gloss)")
	newRun := s.republish(bookID)
	s.changeSentenceText(newRun, original.Sentence, wholeSentence)
	s.prepareKeepingPlan()
	s.page()
	refreshed := s.word("haus")
	require.NotEqual(t, shownMaterial, refreshed.MaterialID, "the word moved onto refreshed material")
	require.Equal(t, wholeSentence, s.material(refreshed.MaterialID).Sentence)

	// The answer posted for the material the card showed counts once and the
	// review log names that material, not the word's current one.
	response := s.post("/study/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	plan := s.dayPlan("de", "2026-11-26")
	assert.Equal(t, 1, plan.AnswerCount, "the answer counts for the card shown")
	for _, item := range plan.Items {
		assert.False(t, item.CompletedAt.IsZero(), "the answer completes the card shown")
	}
	logs := s.reviewLog(word.ID)
	require.Len(t, logs, 2, "one log row for the introduction and one for the refreshed answer")
	assert.Equal(t, shownMaterial, logs[1].MaterialID, "the review log names the material shown")

	repost := s.post("/study/grades", form)
	require.Equal(t, http.StatusSeeOther, repost.Code)
	assert.Equal(t, 1, s.dayPlan("de", "2026-11-26").AnswerCount, "the answer is recorded once")
	assert.Len(t, s.reviewLog(word.ID), 2, "a repeated tap writes no second log row")
}

func TestStudyDiscardAfterARefreshIsSaved(t *testing.T) {
	t.Parallel()

	t.Run("a recognition card", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
		s.clock.Set(berlinTime(t, 25, 22))
		s.introduceAllGotIt()
		s.clock.Set(berlinTime(t, 26, 9))
		page := s.page()
		word := s.progressByLemma("haus")
		require.Equal(t, word.ID, pageProgressID(t, page))
		answer := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		require.Contains(t, answer, `id="study-discard"`)
		action, fields := renderedFormFor(t, answer, `id="study-discard"`)
		assert.Equal(t, "/study/discards", action)
		shownMaterial := fields.Get("material")
		require.NotEmpty(t, shownMaterial)
		original := s.material(shownMaterial)

		// An Analysis update changes the word's sentence while its card is on
		// screen; preparation refreshes the word's material.
		s.provider.answerGloss(wholeSentence, "a house (gloss)")
		newRun := s.republish(bookID)
		s.changeSentenceText(newRun, original.Sentence, wholeSentence)
		s.prepareKeepingPlan()
		s.page()
		refreshed := s.word("haus")
		require.NotEqual(t, shownMaterial, refreshed.MaterialID, "the word moved onto refreshed material")
		require.Equal(t, wholeSentence, s.material(refreshed.MaterialID).Sentence)

		response := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
		discards := s.discards()
		require.Len(t, discards, 1)
		assert.Equal(t, word.StudyItem, discards[0].StudyItem)
		assert.Equal(t, domain.StudyDiscardDiscarded, discards[0].Disposition)
		assert.True(t, s.word("haus").Held, "the discarded word is held")
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		removed := planItemForLemma(t, plan, "haus")
		assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, removed.RemovedReason)
		assert.False(t, removed.Active(), "the word has no active entry in the plan")
	})

	t.Run("a production card", func(t *testing.T) {
		t.Parallel()
		s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
		word := s.seedProductionWords("haus")["haus"]
		s.seedDueProductionReview(word, s.clock.Now().Add(-time.Hour))
		page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
		require.Contains(t, page, `id="study-production-heading"`)
		require.Contains(t, page, `id="study-discard"`)
		action, fields := renderedFormFor(t, page, `id="study-discard"`)
		assert.Equal(t, "/study/discards", action)
		shownMaterial := fields.Get("material")
		require.NotEmpty(t, shownMaterial)
		original := s.material(shownMaterial)
		var bookID string
		require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT book_id::text FROM book_current_analyses WHERE owner_id=$1 LIMIT 1`, s.owner.ID).Scan(&bookID))

		// An Analysis update changes the word's sentence while its Production
		// card is on screen; preparation refreshes the word's material.
		const refreshedSentence = "Gestern war Anna mit dem haus da."
		s.provider.answerGloss(refreshedSentence, "a house (gloss)")
		newRun := s.republish(bookID)
		s.changeSentenceText(newRun, original.Sentence, refreshedSentence)
		var newCorpus, unitID string
		require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT corpus_id::text FROM analysis_runs WHERE owner_id=$1 AND id=$2`,
			s.owner.ID, newRun).Scan(&newCorpus))
		require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT unit_id FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 LIMIT 1`,
			s.owner.ID, newRun, newCorpus).Scan(&unitID))
		s.seedWholeBookReadText(t, bookID, newRun, newCorpus, unitID)
		s.prepareKeepingPlan()
		s.page()
		refreshed := s.progressByID(word.ID)
		require.NotEqual(t, shownMaterial, refreshed.MaterialID, "the word moved onto refreshed material")
		require.Equal(t, refreshedSentence, s.material(refreshed.MaterialID).Sentence)

		response := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
		discards := s.discards()
		require.Len(t, discards, 1)
		assert.Equal(t, word.StudyItem, discards[0].StudyItem)
		assert.Equal(t, domain.StudyDiscardDiscarded, discards[0].Disposition)
		assert.True(t, s.progressByID(word.ID).Held, "the discarded word is held")
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		removed := planItemForLemma(t, plan, "haus")
		assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, removed.RemovedReason)
		assert.False(t, removed.Active(), "the word has no active entry in the plan")
	})
}

func TestStudyAnswerNamingCorrectionReplacedMaterialRecordsNothing(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	s.clock.Set(berlinTime(t, 25, 22))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(t, 26, 9))
	page := s.page()
	word := s.progressByLemma("haus")
	require.Equal(t, word.ID, pageProgressID(t, page))
	form := url.Values{}
	for key, value := range hiddenInputs(page) {
		form.Set(key, value)
	}
	form.Set("grade", "got-it")
	shownMaterial := form.Get("material")
	require.NotEmpty(t, shownMaterial)
	original := s.material(shownMaterial)

	// A Lemma correction replaces the word's material while its card is on
	// screen, and the replacement is prepared on the next Study day.
	s.decide(bookID, "haus", original.SentenceOrdinal, "correct", "hof")
	s.clock.Advance(24 * time.Hour)
	s.page()
	s.prepare("de")
	s.page()
	corrected := s.word("haus")
	require.True(t, corrected.Corrected(), "the word waits on its corrected card")
	require.NotEqual(t, shownMaterial, corrected.MaterialID, "the word moved onto replacement material")

	// The answer posted for the material replaced by the correction records
	// nothing, even across the Study day boundary.
	before := s.word("haus")
	response := s.post("/study/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Len(t, s.reviewLog(word.ID), 1, "a correction-replaced material writes no log")
	after := s.word("haus")
	assert.Equal(t, before.Memory, after.Memory, "a correction-replaced material records no answer")
}

func TestStudyAnswerNamingAnotherWordsMaterialRecordsNothing(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		material func(*studyHarness) string
	}{
		{"another word's material", func(s *studyHarness) string { return s.progressByLemma("buch").MaterialID }},
		{"unknown material", func(*studyHarness) string { return "00000000-0000-4000-8000-0000000000aa" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newStudyHarness(t)
			s.prepared()
			s.take()
			s.setReviewDue("haus", time.Date(2026, 11, 26, 6, 30, 0, 0, time.UTC), time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC))
			s.clock.Set(time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC))
			page := s.page()
			require.Equal(t, s.progressByLemma("haus").ID, pageProgressID(t, page))
			form := url.Values{}
			for key, value := range hiddenInputs(page) {
				form.Set(key, value)
			}
			form.Set("grade", "got-it")
			form.Set("material", tc.material(s))
			require.NotEqual(t, s.progressByLemma("haus").MaterialID, form.Get("material"))
			response := s.post("/study/grades", form)
			require.Equal(t, http.StatusSeeOther, response.Code)
			plan := s.dayPlan("de", "2026-11-26")
			assert.Equal(t, 0, plan.AnswerCount, "the answer records nothing")
			for _, item := range plan.Items {
				assert.True(t, item.CompletedAt.IsZero(), "the answer completes nothing")
			}
			assert.Empty(t, s.reviewLog(s.progressByLemma("haus").ID), "the answer writes no review log")
		})
	}
}

func (s *studyHarness) progressByLemma(lemma string) domain.StudyProgress {
	s.t.Helper()
	for _, word := range s.progress() {
		if word.CanonicalLemma == lemma {
			return word
		}
	}
	s.t.Fatalf("no study progress for %s", lemma)
	return domain.StudyProgress{}
}

// sevenReviewsDue seeds seven German words, introduces all of them Got it and
// moves to the next Study day, when all seven reviews are due in one plan.
func (s *studyHarness) sevenReviewsDue() {
	s.t.Helper()
	words := []testutil.CorpusWord{
		{Lemma: "baum", UPOS: "NOUN", Occurrences: 7},
		{Lemma: "blume", UPOS: "NOUN", Occurrences: 6},
		{Lemma: "brot", UPOS: "NOUN", Occurrences: 5},
		{Lemma: "fisch", UPOS: "NOUN", Occurrences: 4},
		{Lemma: "garten", UPOS: "NOUN", Occurrences: 3},
		{Lemma: "kind", UPOS: "NOUN", Occurrences: 2},
		{Lemma: "katze", UPOS: "NOUN", Occurrences: 1},
	}
	s.preparedBook(words...)
	s.clock.Set(berlinTime(s.t, 25, 22))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(s.t, 26, 9))
}

func TestStudyAgainCardReturnsAfterFiveFurtherAnswersBeforeTheNextPlanEntry(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.sevenReviewsDue()
	studyDay := "2026-11-26"
	page := s.page()
	plan := s.dayPlan("de", studyDay)
	require.Len(t, plan.Items, 7)
	assert.Contains(t, page, "7 reviews left today.")
	firstLemma := plan.Items[0].Item.CanonicalLemma
	require.Equal(t, s.progressByLemma(firstLemma).ID, pageProgressID(t, page))

	require.Equal(t, http.StatusSeeOther, s.gradePlanCardAs(page, "again").Code)
	plan = s.dayPlan("de", studyDay)
	assert.Equal(t, 1, plan.AnswerCount)
	require.NotNil(t, plan.Items[0].ReturnsAfter)
	assert.Equal(t, 6, *plan.Items[0].ReturnsAfter, "answer count 1 plus AgainGap 5")
	assert.True(t, plan.Items[0].CompletedAt.IsZero())
	assert.Equal(t, 7, plan.Remaining())
	assert.Contains(t, s.page(), "7 reviews left today.", "N left does not grow on Again")

	for i := 1; i <= 5; i++ {
		page = s.page()
		require.Equal(t, s.progressByLemma(plan.Items[i].Item.CanonicalLemma).ID, pageProgressID(t, page), "fresh plan entry %d", i)
		require.Equal(t, http.StatusSeeOther, s.gradePlanCardAs(page, "got-it").Code)
	}
	plan = s.dayPlan("de", studyDay)
	require.Equal(t, 6, plan.AnswerCount)
	require.Equal(t, 2, plan.Remaining())

	page = s.page()
	assert.Equal(t, s.progressByLemma(firstLemma).ID, pageProgressID(t, page), "the Again card returns after exactly five further answers, before the last fresh entry")
	assert.Contains(t, page, "2 reviews left today.")
	require.Equal(t, http.StatusSeeOther, s.gradePlanCardAs(page, "got-it").Code)
	plan = s.dayPlan("de", studyDay)
	assert.False(t, plan.Items[0].CompletedAt.IsZero())
	assert.Nil(t, plan.Items[0].ReturnsAfter, "completing the returning entry clears its threshold")
	assert.Equal(t, 7, plan.AnswerCount)
	assert.Len(t, plan.Items, 7, "Again never adds a plan entry")
	assert.Equal(t, 1, plan.Remaining())

	page = s.page()
	assert.Equal(t, s.progressByLemma(plan.Items[6].Item.CanonicalLemma).ID, pageProgressID(t, page))
	last := s.gradePlanCardAs(page, "got-it")
	require.Equal(t, http.StatusSeeOther, last.Code)
	assert.Equal(t, "/study?finished=today&language=de", last.Header().Get("Location"), "the final answer lands on the overview with today's completion")
	assert.True(t, s.dayPlan("de", studyDay).Finished())
	finished := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusSeeOther, finished.Code)
	assert.Equal(t, "/study", finished.Header().Get("Location"), "reopening a finished Today is silent")
}

func TestStudyAgainCardReturnsAtOnceWhenNothingElseIsLeft(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.clock.Set(berlinTime(t, 25, 22))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(t, 26, 9))
	studyDay := "2026-11-26"
	page := s.page()
	plan := s.dayPlan("de", studyDay)
	require.Len(t, plan.Items, 2)
	firstLemma := plan.Items[0].Item.CanonicalLemma
	require.Equal(t, s.progressByLemma(firstLemma).ID, pageProgressID(t, page))

	require.Equal(t, http.StatusSeeOther, s.gradePlanCardAs(page, "again").Code)
	assert.Contains(t, s.page(), "2 reviews left today.")
	page = s.page()
	require.Equal(t, s.progressByLemma(plan.Items[1].Item.CanonicalLemma).ID, pageProgressID(t, page), "the other fresh entry comes first")
	require.Equal(t, http.StatusSeeOther, s.gradePlanCardAs(page, "got-it").Code)

	plan = s.dayPlan("de", studyDay)
	assert.Equal(t, 1, plan.Remaining())
	page = s.page()
	assert.Equal(t, s.progressByLemma(firstLemma).ID, pageProgressID(t, page), "with nothing else left the Again card returns at once")
	assert.Contains(t, page, "1 review left today.")
}

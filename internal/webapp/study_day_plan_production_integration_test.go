//go:build integration

package webapp

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var hiddenInputPattern = regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"`)

// newPlanProductionHarness seeds a German Book holding lemmas and states their
// frequency table, so Today's plan can choose Production cards deterministically.
func newPlanProductionHarness(t *testing.T, lemmas []string, zipfs map[string]float64) *studyHarness {
	t.Helper()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), dictionary: germanFormsIndex(t)})
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": zipfs}))
	s.clock.Set(berlinTime(t, 25, 9))
	words := make([]testutil.CorpusWord, 0, len(lemmas))
	for _, lemma := range lemmas {
		words = append(words, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 1})
	}
	s.seedBook("production", words...)
	return s
}

// seedProductionWords seeds each lemma as a Mature word with a translated
// sentence in Read text, not due for recognition.
func (s *studyHarness) seedProductionWords(lemmas ...string) map[string]domain.StudyProgress {
	s.t.Helper()
	words := make(map[string]domain.StudyProgress, len(lemmas))
	for _, lemma := range lemmas {
		words[lemma] = s.seedProductionWordFor(lemma, "the "+lemma, "Here stands the "+lemma+" in the sentence.")
	}
	return words
}

// seedDueProductionReview gives the word a Production review due before the
// next Study day's start, last reviewed earlier.
func (s *studyHarness) seedDueProductionReview(word domain.StudyProgress, due time.Time) {
	s.t.Helper()
	now := s.clock.Now()
	require.NoError(s.t, s.store.RecordStudyProductionGrade(s.ctx, s.owner.ID, domain.StudyProductionGradeRecord{
		ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now.AddDate(0, 0, -3), StudyDay: domain.StudyDay(now.AddDate(0, 0, -3)),
		After: domain.StudyMemory{
			State: domain.StudyStateReview, Due: due, Stability: 30, Difficulty: 5,
			ScheduledDays: 30, Reps: 1, LastReview: now.AddDate(0, 0, -3),
		},
	}))
}

func planProductionItems(plan domain.StudyDayPlan) []domain.StudyDayPlanItem {
	var items []domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanProductionReview || item.Kind == domain.StudyDayPlanFirstProduction {
			items = append(items, item)
		}
	}
	return items
}

func planItemForLemmaKind(plan domain.StudyDayPlan, lemma string, kind domain.StudyDayPlanItemKind) (domain.StudyDayPlanItem, bool) {
	for _, item := range plan.Items {
		if item.Kind == kind && item.Item.CanonicalLemma == lemma {
			return item, true
		}
	}
	return domain.StudyDayPlanItem{}, false
}

func TestStudyTodayPlansAndServesFiveFirstProductionsInOrder(t *testing.T) {
	t.Parallel()
	lemmas := []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta", "eta"}
	zipfs := map[string]float64{
		"alpha": 4.4, "beta": 4.6, "gamma": 4.2, "delta": 4.8,
		"epsilon": 4.3, "zeta": 3.2, "eta": 4.5,
	}
	s := newPlanProductionHarness(t, lemmas, zipfs)
	words := s.seedProductionWords(lemmas...)
	// zeta is below the Production band, but an include choice admits it and
	// ranks it first. eta is above alpha etc; seven candidates cap at five.
	include, err := s.store.SetStudyProductionChoice(s.ctx, s.owner.ID, "de", words["zeta"].ID, domain.StudyProductionInclude, s.clock.Now())
	require.NoError(t, err)
	require.True(t, include.Changed)

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`, "Today serves the first Production card")
	require.Contains(t, page, "5 reviews left today.")
	require.Contains(t, page, `class="study-session-header"`)

	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	items := planProductionItems(plan)
	require.Len(t, items, domain.FirstProductionsPerDay)
	got := make([]string, len(items))
	positions := make([]int64, len(items))
	for i, item := range items {
		got[i] = item.Item.CanonicalLemma
		positions[i] = item.Position
		assert.Equal(t, domain.StudyDayPlanFirstProduction, item.Kind)
	}
	assert.Equal(t, []string{"zeta", "delta", "beta", "eta", "alpha"}, got,
		"include first, then highest frequency, then the Study key; capped at five")
	assert.True(t, plan.StartedAt.Equal(s.clock.Now()), "serving the Production card starts the plan")
	assert.False(t, items[0].ShownAt.IsZero(), "the served Production entry is marked shown")
	assert.True(t, items[1].ShownAt.IsZero())
	require.Len(t, positions, 5)
	for i := 1; i < len(positions); i++ {
		assert.Less(t, positions[i-1], positions[i])
	}

	// Grading the card completes it and advances to the next planned card.
	form := productionGradeForm(t, page, "got-it")
	response := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	plan = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	assert.Equal(t, 1, plan.AnswerCount)
	first, ok := planItemForLemmaKind(plan, "zeta", domain.StudyDayPlanFirstProduction)
	require.True(t, ok)
	assert.False(t, first.CompletedAt.IsZero())
	assert.Equal(t, 4, plan.Remaining())
	next := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, next, `id="study-production-heading"`)
	require.Contains(t, next, "4 reviews left today.")
}

func TestStudyTodayPlansAndServesDueProductionReviews(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus", "buch"}, map[string]float64{"haus": 4.2, "buch": 4.2})
	words := s.seedProductionWords("haus", "buch")
	due := s.clock.Now().Add(-time.Hour)
	s.seedDueProductionReview(words["haus"], due)
	s.seedDueProductionReview(words["buch"], due.Add(-time.Hour))

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	items := planProductionItems(plan)
	require.Len(t, items, 2)
	assert.Equal(t, []string{"buch", "haus"}, []string{items[0].Item.CanonicalLemma, items[1].Item.CanonicalLemma}, "due order decides")
	for _, item := range items {
		assert.Equal(t, domain.StudyDayPlanProductionReview, item.Kind)
	}
	assert.Equal(t, words["buch"].ID, pageProgressID(t, page))
}

func TestStudyTodayMaintainingPlansProductionWhilePausedHoldsNone(t *testing.T) {
	t.Parallel()
	t.Run("Maintaining includes Production entries", func(t *testing.T) {
		t.Parallel()
		s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
		s.seedProductionWords("haus")
		s.setStatus(domain.StudyStatusMaintaining)
		require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		require.Len(t, planProductionItems(plan), 1, "a Maintaining plan holds Production entries")
	})
	t.Run("Paused holds no Production entries", func(t *testing.T) {
		t.Parallel()
		s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
		word := s.seedProductionWords("haus")["haus"]
		s.makeRecognitionCardDue(word.ID)
		s.setStatus(domain.StudyStatusPaused)
		require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		assert.Empty(t, planProductionItems(plan), "a Paused plan holds no Production entries")
		assert.Len(t, plan.Items, 1, "its recognition review is still planned")
		assert.Equal(t, domain.StudyDayPlanReview, plan.Items[0].Kind)
	})
}

func TestStudyTodayPausingTombstonesUnshownProductionAndUnpausingAddsNothing(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	s.seedProductionWords("haus")
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Len(t, plan.Items, 1)
	require.Equal(t, domain.StudyDayPlanFirstProduction, plan.Items[0].Kind)
	require.True(t, plan.Items[0].ShownAt.IsZero())

	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusPaused, s.clock.Now()))
	paused := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Len(t, paused.Items, 1)
	assert.False(t, paused.Items[0].RemovedAt.IsZero(), "pausing tombstones an unshown Production entry")
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, paused.Items[0].RemovedReason)
	assert.Equal(t, plan.Items[0].Position, paused.Items[0].Position)
	assert.Equal(t, 0, paused.Remaining())

	s.clock.Advance(time.Minute)
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusMaintaining, s.clock.Now()))
	still := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Len(t, still.Items, 1)
	assert.Equal(t, paused.Items, still.Items, "returning from Paused restores nothing that day")
	assert.Equal(t, 0, still.Remaining())

	// The next Study day's plan follows the new status: Maintaining holds
	// Production entries.
	s.clock.Set(berlinTime(t, 26, 6))
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	next := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Len(t, planProductionItems(next), 1)
	assert.Equal(t, domain.StudyDayPlanFirstProduction, planProductionItems(next)[0].Kind)
	assert.Equal(t, 1, next.Remaining())
}

func TestStudyTodayFinishingRequiresProductionEntries(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	s.makeRecognitionCardDue(word.ID)
	s.seedDueProductionReview(word, s.clock.Now().Add(-time.Hour))

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Len(t, plan.Items, 2, "the word has both its recognition and Production entries")
	require.Equal(t, domain.StudyDayPlanReview, plan.Items[0].Kind)
	require.Equal(t, domain.StudyDayPlanProductionReview, plan.Items[1].Kind)

	// Grade the recognition review: the Production entry still holds Today open.
	require.Equal(t, http.StatusSeeOther, s.gradePlanCard(page).Code)
	plan = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.False(t, plan.Items[0].CompletedAt.IsZero())
	assert.True(t, plan.Items[1].CompletedAt.IsZero())
	assert.Equal(t, 1, plan.Remaining(), "the Production entry counts towards finishing")

	next := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, next, `id="study-production-heading"`)
	require.Contains(t, next, "1 review left today.")
	form := productionGradeForm(t, next, "got-it")
	graded := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, graded.Code)
	assert.Equal(t, "/study?finished=today&language=de", graded.Header().Get("Location"), "the final Production grade lands on the overview with today's completion")
	plan = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	assert.True(t, plan.Finished(), "finishing requires the Production entry")
	assert.Equal(t, 2, plan.AnswerCount)
	finished := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusSeeOther, finished.Code)
	assert.Equal(t, "/study", finished.Header().Get("Location"), "reopening a finished Today is silent")
}

func TestStudyTodayProductionAgainReturnsAndGapIsRecorded(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus", "eins", "zwei", "drei"}, map[string]float64{"haus": 4.2})
	words := s.seedProductionWords("haus", "eins", "zwei", "drei")
	word := words["haus"]
	s.seedDueProductionReview(word, s.clock.Now().Add(-time.Hour))
	// Three recognition reviews put a review after the Production entry; the
	// other words are outside any frequency table, so they make no Production
	// entries themselves.
	for _, lemma := range []string{"eins", "zwei", "drei"} {
		s.makeRecognitionCardDue(words[lemma].ID)
	}

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	prodItem, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanProductionReview)
	require.True(t, ok)
	prodID := prodItem.ID
	// Walk the plan until the Production card is served.
	for pageProgressID(t, page) != word.ID {
		require.Equal(t, http.StatusSeeOther, s.gradePlanCard(page).Code)
		page = getAs(t, s.h, "/de/study", s.cookies).Body.String()
	}
	require.Contains(t, page, `id="study-production-heading"`)
	form := productionGradeForm(t, page, "again")
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)

	plan = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	afterAgain := planItemByID(plan, prodID)
	require.NotNil(t, afterAgain)
	assert.True(t, afterAgain.CompletedAt.IsZero(), "Again leaves the entry incomplete")
	require.NotNil(t, afterAgain.ReturnsAfter)
	assert.Equal(t, plan.AnswerCount+domain.AgainGap, *afterAgain.ReturnsAfter, "returns after five further answers")
	assert.Equal(t, 3, plan.AnswerCount)

	// Another card is served while the Again gap stands.
	next := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.NotEqual(t, word.ID, pageProgressID(t, next), "another card comes while the gap stands")
	assert.Contains(t, next, `id="study-card-heading"`)

	// With no other card left, the Again card returns at once and Got it
	// completes it and clears the gap.
	for {
		nextPlan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		activeProd := planItemByID(nextPlan, prodID)
		if activeProd != nil && !activeProd.CompletedAt.IsZero() {
			break
		}
		pageNow := getAs(t, s.h, "/de/study", s.cookies).Body.String()
		if strings.Contains(pageNow, `id="study-production-heading"`) {
			f := productionGradeForm(t, pageNow, "got-it")
			require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", f).Code)
			break
		}
		require.Equal(t, http.StatusSeeOther, s.gradePlanCard(pageNow).Code)
	}
	plan = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	completed := planItemByID(plan, prodID)
	require.NotNil(t, completed)
	assert.False(t, completed.CompletedAt.IsZero())
	assert.Nil(t, completed.ReturnsAfter, "Got it clears the Again gap")
	assert.True(t, plan.Finished())
}

func planItemByID(plan domain.StudyDayPlan, id string) *domain.StudyDayPlanItem {
	for i := range plan.Items {
		if plan.Items[i].ID == id {
			return &plan.Items[i]
		}
	}
	return nil
}

func TestStudyProductionAnswerAfterARefreshCountsForTheCardShown(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), dictionary: germanFormsIndex(t)})
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": productionBandTable}))
	s.clock.Set(berlinTime(t, 25, 9))
	book := s.seedBook("production", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	form := productionGradeForm(t, page, "got-it")
	shownMaterial := form.Get("material")
	require.NotEmpty(t, shownMaterial)
	original := s.material(shownMaterial)

	// An Analysis update changes the word's sentence while its Production card
	// is on screen; preparation refreshes the word's material.
	const refreshedSentence = "Gestern war Anna mit dem haus da."
	s.provider.answerGloss(refreshedSentence, "a house (gloss)")
	newRun := s.republish(book.ID)
	s.changeSentenceText(newRun, original.Sentence, refreshedSentence)
	var newCorpus, unitID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT corpus_id::text FROM analysis_runs WHERE owner_id=$1 AND id=$2`,
		s.owner.ID, newRun).Scan(&newCorpus))
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT unit_id FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 LIMIT 1`,
		s.owner.ID, newRun, newCorpus).Scan(&unitID))
	s.seedWholeBookReadText(t, book.ID, newRun, newCorpus, unitID)
	s.prepareKeepingPlan()
	s.page()
	refreshed := s.progressByID(word.ID)
	require.NotEqual(t, shownMaterial, refreshed.MaterialID, "the word moved onto refreshed material")
	require.Equal(t, refreshedSentence, s.material(refreshed.MaterialID).Sentence)

	// A post naming an unknown material records nothing first.
	unknown := productionGradeForm(t, page, "got-it")
	unknown.Set("material", "00000000-0000-4000-8000-0000000000aa")
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", unknown).Code)
	assert.Equal(t, 0, s.dayPlan("de", domain.StudyDay(s.clock.Now())).AnswerCount, "an unknown material records nothing")
	assert.Empty(t, s.productionLog(word.ID), "an unknown material writes no production log")

	// A failed material read is reported and records nothing.
	base := s.h.services.Store.Study
	s.h.services.Store.Study = failingMaterialReadStore{StudyStore: base, err: errors.New("material unavailable")}
	failed := s.post("/study/production/grades", form)
	s.h.services.Store.Study = base
	require.Equal(t, http.StatusInternalServerError, failed.Code)
	assert.Empty(t, s.productionLog(word.ID), "a failed material read records nothing")

	// The answer posted for the material the card showed counts once and the
	// production log names that material.
	response := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	assert.Equal(t, 1, plan.AnswerCount, "the Production answer counts for the card shown")
	for _, item := range plan.Items {
		assert.False(t, item.CompletedAt.IsZero(), "the Production answer completes the card shown")
	}
	logs := s.productionLog(word.ID)
	require.Len(t, logs, 1)
	assert.Equal(t, shownMaterial, logs[0].MaterialID, "the production log names the material shown")
}

func TestStudyTodayProductionStaleAndDuplicatePostsWriteNothing(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	form := productionGradeForm(t, page, "got-it")
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Equal(t, 1, plan.AnswerCount)
	logs := s.productionLog(word.ID)
	require.Len(t, logs, 1)
	productionBefore, ok := s.productionProgress(word.ID)
	require.True(t, ok)

	// A repeated tap writes neither a log row nor a plan answer.
	replay := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, replay.Code)
	assert.Len(t, s.productionLog(word.ID), 1)
	plan = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	assert.Equal(t, 1, plan.AnswerCount)
	productionAfter, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	assert.Equal(t, productionBefore, productionAfter)

	// A form naming the wrong plan kind is refused with no writes.
	stale := productionGradeForm(t, page, "got-it")
	stale.Set("plan_kind", string(domain.StudyDayPlanReview))
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", stale).Code)
	plan = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	assert.Equal(t, 1, plan.AnswerCount)
	assert.Len(t, s.productionLog(word.ID), 1)
}

func TestStudyTodayProductionGradeCrossingStudyDayBindsToNewPlan(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	due := time.Date(2026, 11, 26, 10, 0, 0, 0, domain.StudyLocation())
	s.seedDueProductionReview(word, due)
	// 04:59 Berlin on 27 November is still the 26 November Study day.
	s.clock.Set(time.Date(2026, 11, 27, 3, 59, 0, 0, time.UTC))
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	form := productionGradeForm(t, page, "got-it")

	s.clock.Set(time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)) // 05:00 Berlin
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)
	oldPlan := s.dayPlan("de", "2026-11-26")
	assert.Equal(t, 0, oldPlan.AnswerCount, "the old form never touches yesterday's plan")
	assert.True(t, oldPlan.Items[0].CompletedAt.IsZero())
	newPlan := s.dayPlan("de", "2026-11-27")
	assert.Equal(t, 1, newPlan.AnswerCount)
	require.Len(t, newPlan.Items, 1)
	assert.Equal(t, domain.StudyDayPlanProductionReview, newPlan.Items[0].Kind)
	require.NotNil(t, newPlan.Items[0].CompletedAt)

	// A replayed old-day form now finds the new entry completed and writes
	// nothing.
	repost := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, repost.Code)
	newPlan = s.dayPlan("de", "2026-11-27")
	assert.Equal(t, 1, newPlan.AnswerCount)
	assert.Len(t, s.productionLog(word.ID), 2, "the setup grade and the bound new-day grade")
}

func TestStudyDiscardCrossingStudyDayIsSaved(t *testing.T) {
	t.Parallel()

	t.Run("a word in the new day's plan", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.prepared()
		s.take()
		s.setReviewDue("haus", time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC), time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC))
		s.setReviewDue("buch", time.Date(2026, 11, 26, 11, 0, 0, 0, time.UTC), time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC))
		// 04:59 Berlin on 27 November is still the 26 November Study day.
		s.clock.Set(time.Date(2026, 11, 27, 3, 59, 0, 0, time.UTC))
		page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		require.Contains(t, page, `id="study-discard"`)
		action, fields := renderedFormFor(t, page, `id="study-discard"`)
		assert.Equal(t, "/study/discards", action)
		assert.Equal(t, "2026-11-26", fields.Get("study_day"))
		word := s.progressByLemma("haus")
		assert.Equal(t, word.ID, fields.Get("progress"))
		oldPlan := s.dayPlan("de", "2026-11-26")

		s.clock.Set(time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)) // 05:00 Berlin
		response := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, response.Code)
		discards := s.discards()
		require.Len(t, discards, 1)
		assert.Equal(t, word.StudyItem, discards[0].StudyItem)
		assert.Equal(t, "/de/study?discarded="+discards[0].ID, response.Header().Get("Location"))
		assert.True(t, s.progressByID(word.ID).Held, "the discarded word is held")
		assert.Equal(t, oldPlan, s.dayPlan("de", "2026-11-26"), "the old plan is unchanged")

		newPlan := s.dayPlan("de", "2026-11-27")
		newEntry := planItemForLemma(t, newPlan, "haus")
		assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, newEntry.RemovedReason)
		assert.False(t, newEntry.Active(), "the word has no active entry in the new plan")

		undo := s.post("/study/discards/"+discards[0].ID+"/undo", url.Values{"language": {"de"}})
		require.Equal(t, http.StatusSeeOther, undo.Code)
		assert.Equal(t, "/de/study", undo.Header().Get("Location"))
		assert.Empty(t, s.discards())
		assert.False(t, s.progressByID(word.ID).Held, "Undo restores the word")
		restored := s.dayPlan("de", "2026-11-27")
		assert.True(t, planItemForLemma(t, restored, "haus").Active(), "same-day Undo restores the new plan's entry")
	})

	t.Run("a word not in the new day's plan", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.prepared()
		// 04:59 Berlin on 27 November is still the 26 November Study day.
		s.clock.Set(time.Date(2026, 11, 27, 3, 59, 0, 0, time.UTC))
		page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		require.Contains(t, page, `id="study-discard"`)
		action, fields := renderedFormFor(t, page, `id="study-discard"`)
		assert.Equal(t, "2026-11-26", fields.Get("study_day"))
		card := s.progressByID(pageProgressID(t, page))
		require.NoError(t, s.store.SetStudyNewWordsPerDay(s.ctx, s.owner.ID, "de", 0, s.clock.Now()))
		oldPlan := s.dayPlan("de", "2026-11-26")

		s.clock.Set(time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)) // 05:00 Berlin
		response := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, response.Code)
		discards := s.discards()
		require.Len(t, discards, 1)
		assert.Equal(t, card.StudyItem, discards[0].StudyItem)
		assert.Equal(t, oldPlan, s.dayPlan("de", "2026-11-26"), "the old plan is unchanged")
		newPlan := s.dayPlan("de", "2026-11-27")
		for _, item := range newPlan.Items {
			assert.NotEqual(t, card.StudyItem, item.Item, "the word has no entry in the new plan")
		}

		undo := s.post("/study/discards/"+discards[0].ID+"/undo", url.Values{"language": {"de"}})
		require.Equal(t, http.StatusSeeOther, undo.Code)
		assert.Equal(t, "/de/study", undo.Header().Get("Location"))
		assert.Empty(t, s.discards())
		restored := s.progressByLemma(card.CanonicalLemma)
		assert.Equal(t, card.StudyItem, restored.StudyItem, "Undo restores the word")
		assert.False(t, restored.Held)
	})
}

func TestStudyProductionDiscardCrossingStudyDayIsSaved(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	// 04:59 Berlin on 27 November is still the 26 November Study day.
	s.clock.Set(time.Date(2026, 11, 27, 3, 59, 0, 0, time.UTC))
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	require.Contains(t, page, `id="study-discard"`)
	action, fields := renderedFormFor(t, page, `id="study-discard"`)
	assert.Equal(t, "/study/discards", action)
	assert.Equal(t, "2026-11-26", fields.Get("study_day"))
	oldPlan := s.dayPlan("de", "2026-11-26")
	require.Len(t, oldPlan.Items, 1)
	_, err := s.store.GetStudyDayPlan(s.ctx, s.owner.ID, "de", "2026-11-27")
	require.ErrorIs(t, err, domain.ErrNotFound, "the new day's plan is not made yet")

	s.clock.Set(time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)) // 05:00 Berlin
	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code)
	discards := s.discards()
	require.Len(t, discards, 1)
	assert.Equal(t, word.StudyItem, discards[0].StudyItem)
	assert.Equal(t, "/de/study?discarded="+discards[0].ID, response.Header().Get("Location"))
	assert.Equal(t, oldPlan, s.dayPlan("de", "2026-11-26"), "the old plan is unchanged")

	newPlan := s.dayPlan("de", "2026-11-27")
	require.Len(t, newPlan.Items, 1)
	newEntry := planItemForLemma(t, newPlan, "haus")
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, newEntry.RemovedReason)
	assert.False(t, newEntry.Active(), "the word has no active entry in the new plan")
	assert.True(t, s.progressByID(word.ID).Held, "the discarded word is held")

	undo := s.post("/study/discards/"+discards[0].ID+"/undo", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, "/de/study", undo.Header().Get("Location"))
	assert.Empty(t, s.discards())
	assert.False(t, s.progressByID(word.ID).Held, "Undo restores the word")
	restored := s.dayPlan("de", "2026-11-27")
	assert.True(t, planItemForLemma(t, restored, "haus").Active(), "same-day Undo restores the new plan's entry")
}

// TestStudyProductionDiscardAfterAnotherTabAnswersRecordsNothing proves a
// Production card answered in one tab cannot be discarded from another tab
// that still shows the earlier Production rep count, on either side of 05:00.
// A form without production_reps is a pre-upgrade page: its count is not
// checked and the same-day rules apply.
func TestStudyProductionDiscardAfterAnotherTabAnswersRecordsNothing(t *testing.T) {
	t.Parallel()

	t.Run("graded in another tab before 05:00", func(t *testing.T) {
		t.Parallel()
		s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
		word := s.seedProductionWords("haus")["haus"]
		// 04:59 Berlin on 27 November is still the 26 November Study day.
		s.clock.Set(time.Date(2026, 11, 27, 3, 59, 0, 0, time.UTC))
		page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
		require.Contains(t, page, `id="study-production-heading"`)
		action, discard := renderedFormFor(t, page, `id="study-discard"`)
		assert.Equal(t, "0", discard.Get("production_reps"))
		require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", productionGradeForm(t, page, "got-it")).Code)
		production, ok := s.productionProgress(word.ID)
		require.True(t, ok)
		require.NotZero(t, production.Memory.Reps, "the other tab's grade moves the Production rep count")

		s.clock.Set(time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)) // 05:00 Berlin
		response := s.post(action, discard)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		assert.Empty(t, s.discards(), "the stale Discard records nothing")
		assert.False(t, s.progressByID(word.ID).Held, "the word stays unheld")
		assert.Len(t, s.productionLog(word.ID), 1, "only the other tab's grade is logged")
	})

	t.Run("graded Again in another tab on the same day", func(t *testing.T) {
		t.Parallel()
		s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
		word := s.seedProductionWords("haus")["haus"]
		page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
		require.Contains(t, page, `id="study-production-heading"`)
		action, discard := renderedFormFor(t, page, `id="study-discard"`)
		assert.Equal(t, "0", discard.Get("production_reps"))
		require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", productionGradeForm(t, page, "again")).Code)
		production, ok := s.productionProgress(word.ID)
		require.True(t, ok)
		require.NotZero(t, production.Memory.Reps, "the other tab's Again moves the Production rep count")

		response := s.post(action, discard)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		assert.Empty(t, s.discards(), "the stale Discard records nothing")
		assert.False(t, s.progressByID(word.ID).Held, "the word stays unheld")
	})

	t.Run("a pre-upgrade form without both fields ignores the Production rep count", func(t *testing.T) {
		t.Parallel()
		s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
		word := s.seedProductionWords("haus")["haus"]
		page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
		require.Contains(t, page, `id="study-production-heading"`)
		action, discard := renderedFormFor(t, page, `id="study-discard"`)
		discard.Del("production_reps")
		discard.Del("study_day")
		require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", productionGradeForm(t, page, "again")).Code)
		production, ok := s.productionProgress(word.ID)
		require.True(t, ok)
		require.NotZero(t, production.Memory.Reps, "the other tab's Again moves the Production rep count")

		response := s.post(action, discard)
		require.Equal(t, http.StatusSeeOther, response.Code)
		discards := s.discards()
		require.Len(t, discards, 1, "the pre-upgrade form's count is not checked")
		assert.Equal(t, word.StudyItem, discards[0].StudyItem)
		assert.Equal(t, "/de/study?discarded="+discards[0].ID, response.Header().Get("Location"))
	})

	t.Run("a pre-upgrade form without both fields keeps same-day rules after 05:00", func(t *testing.T) {
		t.Parallel()
		s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
		word := s.seedProductionWords("haus")["haus"]
		// 04:59 Berlin on 27 November is still the 26 November Study day.
		s.clock.Set(time.Date(2026, 11, 27, 3, 59, 0, 0, time.UTC))
		page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
		require.Contains(t, page, `id="study-production-heading"`)
		action, discard := renderedFormFor(t, page, `id="study-discard"`)
		discard.Del("production_reps")
		discard.Del("study_day")
		assert.Empty(t, discard.Get("study_day"))

		s.clock.Set(time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)) // 05:00 Berlin
		require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", productionGradeForm(t, page, "got-it")).Code)
		response := s.post(action, discard)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		assert.Empty(t, s.discards(), "its missing field keeps the same-day entry rule")
		assert.False(t, s.progressByID(word.ID).Held, "the word stays unheld")
	})
}

func TestStudyTodayProductionRevealAndGradeWithoutJavaScript(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	// Make the plan without serving it, so the reveal can prove it marks nothing.
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Len(t, plan.Items, 1)
	item := plan.Items[0]
	require.Equal(t, domain.StudyDayPlanFirstProduction, item.Kind)

	reveal := getAs(t, s.h,
		"/de/study?answer=1&production=1&card="+word.ID+"&context_kind=introducing&plan_kind="+string(item.Kind),
		s.cookies).Body.String()
	require.Contains(t, reveal, `id="study-production-heading"`)
	require.Contains(t, reveal, `<mark class="study-card__target" data-study-answer>haus</mark>`, "no-JS reveal fills the blank")
	require.Contains(t, reveal, "Here stands the haus in the sentence.")
	unchanged := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	assert.True(t, unchanged.StartedAt.IsZero(), "a reveal never starts the plan")
	assert.True(t, unchanged.Items[0].ShownAt.IsZero(), "a reveal never marks the entry shown")

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	require.Contains(t, page, `id="study-production-sentence"`)
	require.Contains(t, page, `name="plan_kind"`)
	require.Contains(t, page, "1 review left today.")
	form := productionGradeForm(t, page, "got-it")
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)
	final := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	assert.True(t, final.Finished())
	assert.Equal(t, 1, final.AnswerCount)
}

func TestStudyTodayProductionExcludeTombstonesShownEntryAndUndoRestoresWithoutStuckCount(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	before := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Len(t, before.Items, 1)
	shownAt := before.Items[0].ShownAt
	require.False(t, shownAt.IsZero(), "the entry was shown before exclude")

	response := s.post("/study/production/choices", url.Values{
		"language": {"de"}, "progress": {word.ID}, "choice": {"exclude"}, "source": {"production"},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
	parsed, token := locationToken(t, response.Header().Get("Location"))
	assert.Equal(t, "/de/study", parsed.Path)
	require.NotEmpty(t, token)

	excluded := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Len(t, excluded.Items, 1)
	assert.False(t, excluded.Items[0].RemovedAt.IsZero(), "a shown Production entry is tombstoned")
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, excluded.Items[0].RemovedReason)
	assert.Equal(t, before.Items[0].Position, excluded.Items[0].Position, "the tombstone moves no position")
	assert.True(t, excluded.Items[0].CompletedAt.IsZero(), "no grade is faked")
	assert.True(t, excluded.Items[0].ShownAt.Equal(shownAt))
	assert.Equal(t, 0, excluded.Remaining(), "a removed entry does not stick in the count")
	assert.True(t, excluded.Finished())
	_, ok := s.productionProgress(word.ID)
	assert.False(t, ok, "exclude writes no Production progress")

	dayPage := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	require.Contains(t, dayPage, `id="study-production-choice-undo"`, "the Undo offer renders before the empty-plan redirect")
	require.NotContains(t, dayPage, `id="study-finished"`, "no finished page is rendered")

	undo := s.post("/study/production/choices/undo", url.Values{
		"csrf_token": {s.cookies[0].Value}, "language": {"de"}, "undo_token": {token},
	})
	require.Equal(t, http.StatusSeeOther, undo.Code)
	restored := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Len(t, restored.Items, 1)
	assert.True(t, restored.Items[0].RemovedAt.IsZero(), "same-day undo clears the tombstone")
	assert.Empty(t, restored.Items[0].RemovedReason)
	assert.Equal(t, before.Items[0].Position, restored.Items[0].Position)
	assert.Equal(t, 1, restored.Remaining(), "undo restores the count without a stuck entry")
	repage := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, repage, `id="study-production-heading"`, "the restored Production card is served again")
}

func TestStudyTodayRecognitionLapseTombstonesProductionEntry(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	s.makeRecognitionCardDue(word.ID)
	s.seedDueProductionReview(word, s.clock.Now().Add(-time.Hour))
	productionBefore, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	logsBefore := s.productionLog(word.ID)
	require.Len(t, logsBefore, 1)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	prodBefore, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanProductionReview)
	require.True(t, ok)

	// Reveal and grade the recognition review Again: the word lapses.
	revealed := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, revealed, `id="study-dont-practise-producing"`)
	form := url.Values{"grade": {"again"}}
	hidden := hiddenInputs(revealed)
	for key, value := range hidden {
		if _, set := form[key]; !set && key != "grade" {
			form.Set(key, value)
		}
	}
	response := s.post("/study/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)

	plan = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	prodAfter := planItemByID(plan, prodBefore.ID)
	require.NotNil(t, prodAfter)
	assert.False(t, prodAfter.RemovedAt.IsZero(), "a recognition lapse tombstones the Production entry")
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, prodAfter.RemovedReason)
	assert.True(t, prodAfter.CompletedAt.IsZero())
	assert.Equal(t, prodBefore.Position, prodAfter.Position)
	assert.Equal(t, 1, plan.Remaining(), "the lapsed Production entry leaves the count")
	productionAfter, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	assert.Equal(t, productionBefore, productionAfter, "the lapse changes no Production progress")
	assert.Equal(t, logsBefore, s.productionLog(word.ID), "the lapse writes no Production log")
}

func TestStudyTodayProductionProgressIsKeptAndScheduledNextDay(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	form := productionGradeForm(t, page, "got-it")
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)
	production, ok := s.productionProgress(word.ID)
	require.True(t, ok, "grading the planned Production card creates Production progress")
	assert.Equal(t, domain.StudyStateReview, production.Memory.State)
	assert.True(t, domain.NextStudyDayStart(s.clock.Now()).Equal(production.Memory.Due))

	s.clock.Set(berlinTime(t, 26, 6))
	page = getAs(t, s.h, "/de/study", s.cookies).Body.String()
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	item, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanProductionReview)
	require.True(t, ok, "the Production progress made Today is scheduled the next day")
	assert.True(t, item.RemovedAt.IsZero())
	require.Contains(t, page, `id="study-production-heading"`)
}

// hiddenInputs reads hidden inputs from the page's first matching form area.
func hiddenInputs(page string) map[string]string {
	inputs := hiddenInputPattern.FindAllStringSubmatch(page, -1)
	values := map[string]string{}
	for _, match := range inputs {
		if _, set := values[match[1]]; !set {
			values[match[1]] = match[2]
		}
	}
	return values
}

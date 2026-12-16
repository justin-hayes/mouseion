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

func setProductionChoice(t *testing.T, s *studyHarness, progressID string) {
	t.Helper()
	_, err := s.store.SetStudyProductionChoice(s.ctx, s.owner.ID, "de", progressID, domain.StudyProductionInclude, s.clock.Now())
	require.NoError(t, err)
}

func postProductionChoice(t *testing.T, s *studyHarness, progressID string, choice domain.StudyProductionChoice, source string) string {
	t.Helper()
	response := s.post("/study/production/choices", url.Values{
		"language": {"de"}, "progress": {progressID},
		"choice": {string(choice)}, "source": {source},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
	parsed, token := locationToken(t, response.Header().Get("Location"))
	require.NotEmpty(t, parsed.Path)
	return token
}

func undoProductionChoice(t *testing.T, s *studyHarness, token string) {
	t.Helper()
	response := s.post("/study/production/choices/undo", url.Values{
		"language": {"de"}, "undo_token": {token},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
}

// TestStudyTodayProductionExcludeRemovesShownAndUnshownAndUndoRestores proves
// Don't practise producing tombstones both a word whose served Production entry
// was shown and a word whose entry was still unshown, drops N left, restores
// them in place on its same-day Undo, and refuses a stale grade of a removed
// entry without writing anything.
func TestStudyTodayProductionExcludeRemovesShownAndUnshownAndUndoRestores(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus", "buch"}, map[string]float64{"haus": 4.6, "buch": 4.2})
	words := s.seedProductionWords("haus", "buch")
	setProductionChoice(t, s, words["haus"].ID)
	setProductionChoice(t, s, words["buch"].ID)

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	require.Contains(t, page, "2 reviews left today.")
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	hausItem, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanFirstProduction)
	require.True(t, ok)
	buchItem, ok := planItemForLemmaKind(plan, "buch", domain.StudyDayPlanFirstProduction)
	require.True(t, ok)
	require.False(t, hausItem.ShownAt.IsZero(), "the first served Production entry is shown")
	require.True(t, buchItem.ShownAt.IsZero(), "the unshown Production entry stays unshown")

	// Exclude the word whose entry is unshown.
	buchToken := postProductionChoice(t, s, words["buch"].ID, domain.StudyProductionExclude, "production")
	stored := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	buchAfter := planItemByID(stored, buchItem.ID)
	require.NotNil(t, buchAfter)
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, buchAfter.RemovedReason)
	assert.False(t, buchAfter.RemovedAt.IsZero())
	assert.True(t, buchAfter.ShownAt.IsZero())
	assert.Equal(t, buchItem.Position, buchAfter.Position)
	assert.Equal(t, 1, stored.Remaining())
	assert.Equal(t, 1, todayRemaining(t, s.page()))

	undoProductionChoice(t, s, buchToken)
	stored = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	buchRestored := planItemByID(stored, buchItem.ID)
	require.NotNil(t, buchRestored)
	assert.True(t, buchRestored.Active())
	assert.True(t, buchRestored.ShownAt.IsZero())
	assert.Equal(t, buchItem.Position, buchRestored.Position)
	assert.Equal(t, 2, stored.Remaining(), "same-day undo restores the tombstone in its place")

	// The shown Production card is excluded from its own answer side.
	page = s.page()
	form := productionGradeForm(t, page, "got-it")
	hausToken := postProductionChoice(t, s, words["haus"].ID, domain.StudyProductionExclude, "production")
	stored = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	hausAfter := planItemByID(stored, hausItem.ID)
	require.NotNil(t, hausAfter)
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, hausAfter.RemovedReason)
	assert.False(t, hausAfter.RemovedAt.IsZero())
	assert.True(t, hausAfter.ShownAt.Equal(hausItem.ShownAt), "the shown mark is history")
	assert.True(t, hausAfter.CompletedAt.IsZero(), "the removal fakes no grade")
	assert.Equal(t, hausItem.Position, hausAfter.Position)
	assert.Equal(t, 1, stored.Remaining())
	assert.Equal(t, 1, todayRemaining(t, s.page()))

	// A stale grade posted from the removed card writes nothing: no Production
	// progress or log, and no plan answer or completion.
	response := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	stored = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	assert.Equal(t, 0, stored.AnswerCount, "a stale grade does not count")
	assert.True(t, planItemByID(stored, hausItem.ID).CompletedAt.IsZero())
	_, ok = s.productionProgress(words["haus"].ID)
	assert.False(t, ok, "a stale grade writes no Production progress")
	assert.Empty(t, s.productionLog(words["haus"].ID), "a stale grade writes no Production log")

	undoProductionChoice(t, s, hausToken)
	stored = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	hausRestored := planItemByID(stored, hausItem.ID)
	require.NotNil(t, hausRestored)
	assert.True(t, hausRestored.Active(), "same-day undo restores the shown entry")
	assert.True(t, hausRestored.ShownAt.Equal(hausItem.ShownAt))
	assert.Equal(t, hausItem.Position, hausRestored.Position)
	assert.Equal(t, 2, stored.Remaining())
	assert.Equal(t, 2, todayRemaining(t, s.page()))
}

// TestStudyTodayProductionExcludeUndoNextDayLeavesOldPlan proves a next-day
// choice undo restores the choice but never touches the old Study day's plan.
func TestStudyTodayProductionExcludeUndoNextDayLeavesOldPlan(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	setProductionChoice(t, s, word.ID)
	day := domain.StudyDay(s.clock.Now())
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	token := postProductionChoice(t, s, word.ID, domain.StudyProductionExclude, "production")
	removed := planItemByID(s.dayPlan("de", day), planProductionItems(s.dayPlan("de", day))[0].ID)
	require.NotNil(t, removed)
	require.Equal(t, domain.StudyDayPlanRemovedIneligible, removed.RemovedReason)

	s.clock.Set(berlinTime(t, 26, 9))
	undoProductionChoice(t, s, token)

	oldPlan := s.dayPlan("de", day)
	entry := planItemByID(oldPlan, removed.ID)
	require.NotNil(t, entry)
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, entry.RemovedReason, "the old plan stays as it stands")
	assert.True(t, removed.RemovedAt.Equal(entry.RemovedAt), "the old removal time is unchanged")
	assert.Equal(t, 0, oldPlan.Remaining())
	choices, err := s.store.ListStudyProductionChoices(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyProductionInclude, choices[word.StudyItem], "the undo itself restored the previous choice")
}

// TestStudyTodayProductionExcludeFreshIncludeDoesNotRestore proves a fresh
// Practise producing choice mid-day does not clear an ineligible Production
// tombstone.
func TestStudyTodayProductionExcludeFreshIncludeDoesNotRestore(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	s.makeRecognitionCardDue(word.ID)

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-dont-practise-producing"`)
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	prodItem, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanFirstProduction)
	require.True(t, ok)

	postProductionChoice(t, s, word.ID, domain.StudyProductionExclude, "recognition")
	stored := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	excluded := planItemByID(stored, prodItem.ID)
	require.NotNil(t, excluded)
	require.Equal(t, domain.StudyDayPlanRemovedIneligible, excluded.RemovedReason)
	require.Equal(t, 1, stored.Remaining(), "the recognition review still counts")

	// Practise producing mid-day is a new choice, not an undo.
	postProductionChoice(t, s, word.ID, domain.StudyProductionInclude, "recognition")
	stored = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	stillRemoved := planItemByID(stored, prodItem.ID)
	require.NotNil(t, stillRemoved)
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, stillRemoved.RemovedReason, "a fresh include never restores a tombstone")
	assert.False(t, stillRemoved.RemovedAt.IsZero())
	assert.Equal(t, 1, stored.Remaining())
	choices, err := s.store.ListStudyProductionChoices(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyProductionInclude, choices[word.StudyItem])
}

// TestStudyTodayProductionCompletedEntryStaysThroughExcludeAndUndo proves a
// completed Production entry and its Production progress and log survive
// another word's exclude and same-day undo.
func TestStudyTodayProductionCompletedEntryStaysThroughExcludeAndUndo(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus", "buch"}, map[string]float64{"haus": 4.6, "buch": 4.2})
	words := s.seedProductionWords("haus", "buch")
	setProductionChoice(t, s, words["haus"].ID)
	setProductionChoice(t, s, words["buch"].ID)

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	require.Equal(t, words["haus"].ID, pageProgressID(t, page), "haus is served first")
	form := productionGradeForm(t, page, "got-it")
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	hausItem, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanFirstProduction)
	require.True(t, ok)
	require.False(t, hausItem.CompletedAt.IsZero())
	productionBefore, ok := s.productionProgress(words["haus"].ID)
	require.True(t, ok)
	logsBefore := s.productionLog(words["haus"].ID)
	require.Len(t, logsBefore, 1)

	token := postProductionChoice(t, s, words["buch"].ID, domain.StudyProductionExclude, "production")
	undoProductionChoice(t, s, token)

	after := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	completed := planItemByID(after, hausItem.ID)
	require.NotNil(t, completed)
	assert.False(t, completed.CompletedAt.IsZero(), "the completed entry stays complete")
	assert.True(t, completed.RemovedAt.IsZero())
	assert.Equal(t, 1, after.AnswerCount)
	productionAfter, ok := s.productionProgress(words["haus"].ID)
	require.True(t, ok)
	assert.Equal(t, productionBefore, productionAfter, "Production progress is kept")
	assert.Equal(t, logsBefore, s.productionLog(words["haus"].ID), "Production log is kept")
}

// TestStudyTodayProductionChoiceUndoLeavesOtherReasons proves a choice undo
// clears only ineligible tombstones, never held, withdrawn or status ones.
func TestStudyTodayProductionChoiceUndoLeavesOtherReasons(t *testing.T) {
	t.Parallel()
	for _, reason := range []domain.StudyDayPlanRemovalReason{domain.StudyDayPlanRemovedHeld, domain.StudyDayPlanRemovedWithdrawn} {
		t.Run(string(reason), func(t *testing.T) {
			t.Parallel()
			s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
			word := s.seedProductionWords("haus")["haus"]
			setProductionChoice(t, s, word.ID)
			require.Contains(t, getAs(t, s.h, "/de/study", s.cookies).Body.String(), `id="study-production-heading"`)
			token := postProductionChoice(t, s, word.ID, domain.StudyProductionExclude, "production")
			plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
			item := planProductionItems(plan)[0]
			require.Equal(t, domain.StudyDayPlanRemovedIneligible, item.RemovedReason)
			s.exec(`UPDATE study_day_plan_item SET removed_reason = $2 WHERE owner_id = $1 AND id = $3`,
				s.owner.ID, string(reason), item.ID)
			undoProductionChoice(t, s, token)
			after := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
			still := planItemByID(after, item.ID)
			require.NotNil(t, still)
			assert.Equal(t, reason, still.RemovedReason, "choice undo never clears another removal reason")
			assert.False(t, still.RemovedAt.IsZero())
			assert.Equal(t, 0, after.Remaining())
		})
	}
	t.Run("status", func(t *testing.T) {
		t.Parallel()
		s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
		word := s.seedProductionWords("haus")["haus"]
		setProductionChoice(t, s, word.ID)
		require.NoError(t, s.planner.PlanDayRollover(s.ctx))
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		item := planProductionItems(plan)[0]
		require.True(t, item.ShownAt.IsZero())
		require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusPaused, s.clock.Now()))
		paused := planItemByID(s.dayPlan("de", domain.StudyDay(s.clock.Now())), item.ID)
		require.NotNil(t, paused)
		require.Equal(t, domain.StudyDayPlanRemovedStatus, paused.RemovedReason)

		token := postProductionChoice(t, s, word.ID, domain.StudyProductionExclude, "production")
		undoProductionChoice(t, s, token)
		after := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		still := planItemByID(after, item.ID)
		require.NotNil(t, still)
		assert.Equal(t, domain.StudyDayPlanRemovedStatus, still.RemovedReason, "choice undo never clears a status tombstone")
		assert.Equal(t, 0, after.Remaining())
	})
}

// TestStudyTodayProductionShownCardGradesAfterLastCueDisappears proves grading
// a displayed Production card binds to the sentence and material context shown,
// even after its last usable cue disappears from Read text.
func TestStudyTodayProductionShownCardGradesAfterLastCueDisappears(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	form := productionGradeForm(t, page, "got-it")
	s.clearBookReadText(t, domain.Book{ID: s.productionOccurrenceOf(t, "haus").BookID})

	response := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Len(t, plan.Items, 1)
	assert.False(t, plan.Items[0].CompletedAt.IsZero(), "the displayed card completes the plan entry")
	assert.Equal(t, 1, plan.AnswerCount)
	assert.True(t, plan.Finished())
	logs := s.productionLog(word.ID)
	require.Len(t, logs, 1, "the grade logs the displayed sentence")
	assert.Equal(t, domain.ReviewContextIntroducing, logs[0].ContextKind)
	assert.Empty(t, logs[0].ReviewContextID)
}

// TestStudyTodayProductionShownEntryLeavesPlanWhenLastCueDisappears proves an
// already shown Production entry whose last usable cue is gone before its
// answer leaves the plan ineligible instead of stranding N left, and its old
// form records nothing afterwards.
func TestStudyTodayProductionShownEntryLeavesPlanWhenLastCueDisappears(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	form := productionGradeForm(t, page, "got-it")
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	item := planProductionItems(plan)[0]
	require.False(t, item.ShownAt.IsZero())
	s.clearBookReadText(t, domain.Book{ID: s.productionOccurrenceOf(t, "haus").BookID})

	reopened := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusSeeOther, reopened.Code, "nothing is left to serve, so Today returns to the overview")
	assert.Equal(t, "/study", reopened.Header().Get("Location"))
	stored := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	after := planItemByID(stored, item.ID)
	require.NotNil(t, after)
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, after.RemovedReason, "the shown entry leaves when its cue is gone")
	assert.False(t, after.RemovedAt.IsZero())
	assert.True(t, after.CompletedAt.IsZero())
	assert.True(t, after.ShownAt.Equal(item.ShownAt))
	assert.Equal(t, 0, stored.Remaining())
	assert.True(t, stored.Finished())

	response := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	stored = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	assert.Equal(t, 0, stored.AnswerCount, "a stale form for the removed entry writes nothing")
	_, ok := s.productionProgress(word.ID)
	assert.False(t, ok, "no Production progress is created")
	assert.Empty(t, s.productionLog(word.ID), "no Production log is written")
}

// TestStudyTodayProductionExcludeRemovesAgainEntryAndUndoRestoresIt proves an
// active Production entry answered Again is tombstoned by exclude and restored
// by its same-day undo with its Again return threshold kept.
func TestStudyTodayProductionExcludeRemovesAgainEntryAndUndoRestoresIt(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	s.seedDueProductionReview(word, s.clock.Now().Add(-time.Hour))
	setProductionChoice(t, s, word.ID)

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	form := productionGradeForm(t, page, "again")
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Len(t, plan.Items, 1)
	item := plan.Items[0]
	require.NotNil(t, item.ReturnsAfter)
	require.True(t, item.CompletedAt.IsZero())
	require.True(t, item.Active())

	token := postProductionChoice(t, s, word.ID, domain.StudyProductionExclude, "production")
	removed := planItemByID(s.dayPlan("de", domain.StudyDay(s.clock.Now())), item.ID)
	require.NotNil(t, removed)
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, removed.RemovedReason)
	require.NotNil(t, removed.ReturnsAfter)
	assert.Equal(t, *item.ReturnsAfter, *removed.ReturnsAfter, "the removal keeps the Again threshold as history")
	assert.Equal(t, 0, s.dayPlan("de", domain.StudyDay(s.clock.Now())).Remaining())

	undoProductionChoice(t, s, token)
	restored := planItemByID(s.dayPlan("de", domain.StudyDay(s.clock.Now())), item.ID)
	require.NotNil(t, restored)
	assert.True(t, restored.Active(), "same-day undo restores an Again entry")
	require.NotNil(t, restored.ReturnsAfter)
	assert.Equal(t, *item.ReturnsAfter, *restored.ReturnsAfter)
}

// TestStudyTodayProductionUnshownEntryLeavesPlanWhenCueGone proves an unshown
// Production entry whose last usable sentence is gone leaves ineligible when
// Today would serve it.
func TestStudyTodayProductionUnshownEntryLeavesPlanWhenCueGone(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Len(t, plan.Items, 1)
	item := plan.Items[0]
	require.True(t, item.ShownAt.IsZero())
	s.clearBookReadText(t, domain.Book{ID: s.productionOccurrenceOf(t, "haus").BookID})

	page := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusSeeOther, page.Code, "nothing is left to serve, so Today returns to the overview")
	assert.Equal(t, "/study", page.Header().Get("Location"))
	stored := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	after := planItemByID(stored, item.ID)
	require.NotNil(t, after)
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, after.RemovedReason)
	assert.False(t, after.RemovedAt.IsZero())
	assert.True(t, after.ShownAt.IsZero())
	assert.Equal(t, 0, stored.Remaining())
	assert.True(t, stored.Finished())
	_, ok := s.productionProgress(word.ID)
	assert.False(t, ok, "no Production progress is created")
	assert.Empty(t, s.productionLog(word.ID), "no Production log is written")
}

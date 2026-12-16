package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func planNewWordEntries(plan domain.StudyDayPlan) []domain.StudyDayPlanItem {
	var items []domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord {
			items = append(items, item)
		}
	}
	return items
}

func planActiveNewWordCount(plan domain.StudyDayPlan) int {
	count := 0
	for _, item := range planNewWordEntries(plan) {
		if item.Active() {
			count++
		}
	}
	return count
}

func studyDayPlanSettingRecomputeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	planStore, settings := h.StudyDayPlan(), h.StudyLanguageSettings()
	dueReviewProgress(t, h, owner, now, "weg")
	for _, lemma := range []string{"haus", "buch", "tisch", "kind", "wasser"} {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 0, now))
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 1, "setting zero plans only the due review")
	review := plan.Items[0]
	require.Equal(t, domain.StudyDayPlanReview, review.Kind)

	// Raising the setting adds ready candidates in reading order.
	at := now.Add(time.Minute)
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 5, at))
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 5, planActiveNewWordCount(stored), "raising adds ready candidates up to the setting")
	assert.Equal(t, review.ID, stored.Items[0].ID)
	assert.Equal(t, review.Position, stored.Items[0].Position, "a review never moves")

	// A shown new word counts towards the setting and keeps its place when the
	// setting is lowered to zero: every unshown new word leaves from the end.
	newWords := planNewWordEntries(stored)
	shown := newWords[0]
	shownAt := at.Add(time.Minute)
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, plan.ID, shown.ID, shownAt))
	lowerAt := at.Add(2 * time.Minute)
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 0, lowerAt))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 1, planActiveNewWordCount(stored), "the shown entry counts and stays")
	byID := map[string]domain.StudyDayPlanItem{}
	for _, item := range stored.Items {
		byID[item.ID] = item
	}
	assert.Equal(t, review.Position, byID[review.ID].Position, "the review keeps its position")
	assert.Equal(t, shown.Position, byID[shown.ID].Position, "the shown new word keeps its position")
	kept := planEntryByID(t, stored, shown.ID)
	assert.True(t, kept.Active(), "the shown new word stays active")
	var removedIDs []string
	for _, item := range planNewWordEntries(stored) {
		if item.RemovedAt.IsZero() {
			continue
		}
		assert.Equal(t, domain.StudyDayPlanRemovedSetting, item.RemovedReason)
		assert.True(t, lowerAt.Equal(item.RemovedAt))
		assert.True(t, item.ShownAt.IsZero(), "only unshown entries are removed")
		removedIDs = append(removedIDs, item.ID)
	}
	require.Len(t, removedIDs, 4)
	positions := map[int64]bool{}
	identities := map[domain.StudyItem]bool{}
	for _, item := range stored.Items {
		assert.False(t, positions[item.Position], "every plan entry keeps a unique position")
		positions[item.Position] = true
		if item.Kind == domain.StudyDayPlanNewWord && item.RemovedAt.IsZero() {
			assert.False(t, identities[item.Item], "no duplicate new-word identity")
			identities[item.Item] = true
		}
	}

	// Raising again restores the setting-tombstoned rows rather than inserting
	// duplicate entries for the same identities.
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 5, lowerAt.Add(time.Minute)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 5, planActiveNewWordCount(stored))
	seenIdentities := map[domain.StudyItem]bool{}
	restoredIDs := []string{}
	for _, item := range planNewWordEntries(stored) {
		assert.False(t, seenIdentities[item.Item], "no duplicate new-word identity after raising")
		seenIdentities[item.Item] = true
		if item.RemovedAt.IsZero() && item.ID != shown.ID {
			restoredIDs = append(restoredIDs, item.ID)
		}
	}
	require.Len(t, restoredIDs, 4)
	assert.ElementsMatch(t, removedIDs, restoredIDs, "raising restores the existing tombstoned rows")

	// A fresh Paused plan holds no new words; the setting is still saved.
	casa := studyNoun("casa")
	casa.Language = "it"
	readyNewWordCandidate(t, h, owner, casa)
	require.NoError(t, settings.SetStudyLanguageStatus(owner, "it", domain.StudyStatusPaused, now))
	pausedPlan, err := planStore.EnsureStudyDayPlan(owner, "it", now)
	require.NoError(t, err)
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, "it", 30, now.Add(time.Minute)))
	pausedAfter, err := planStore.GetStudyDayPlan(owner, "it", "2026-11-25")
	require.NoError(t, err)
	assert.Empty(t, pausedAfter.Items, "a setting change adds no new words under Paused")
	assert.Equal(t, pausedPlan, pausedAfter)
	setting, err := settings.StudyNewWordsPerDay(owner, "it")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(30), setting)
}

func planEntryByID(t *testing.T, plan domain.StudyDayPlan, id string) domain.StudyDayPlanItem {
	t.Helper()
	for _, item := range plan.Items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("plan has no entry %s", id)
	return domain.StudyDayPlanItem{}
}

func studyDayPlanNoNewWordsTodayScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	planStore, settings := h.StudyDayPlan(), h.StudyLanguageSettings()
	dueReviewProgress(t, h, owner, now, "weg")
	for _, lemma := range []string{"eins", "zwei", "drei"} {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 5, now))
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 4)
	review := plan.Items[0]
	newWords := planNewWordEntries(plan)
	require.Len(t, newWords, 3)
	shown := newWords[0]
	at := now.Add(time.Minute)
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, plan.ID, shown.ID, at))
	original := map[string]domain.StudyDayPlanItem{}
	for _, item := range plan.Items {
		original[item.ID] = item
	}

	flagAt := now.Add(2 * time.Minute)
	require.NoError(t, planStore.SetNoNewWordsToday(owner, Language, true, flagAt))
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.True(t, stored.NoNewWordsToday)
	assert.Equal(t, review.Position, planEntryByID(t, stored, review.ID).Position, "the review never moves")
	assert.Equal(t, shown.Position, planEntryByID(t, stored, shown.ID).Position, "a shown new word never moves")
	assert.True(t, planEntryByID(t, stored, shown.ID).Active(), "a shown new word stays")
	var removed []domain.StudyDayPlanItem
	for _, item := range planNewWordEntries(stored) {
		if item.ID == shown.ID {
			continue
		}
		assert.Equal(t, domain.StudyDayPlanRemovedSetting, item.RemovedReason)
		assert.True(t, flagAt.Equal(item.RemovedAt))
		assert.Equal(t, original[item.ID].Position, item.Position, "removal keeps the entry's position")
		removed = append(removed, item)
	}
	require.Len(t, removed, 2)
	assert.Equal(t, 2, stored.Remaining(), "only the review and the shown new word remain")

	// Repeating the choice changes nothing.
	require.NoError(t, planStore.SetNoNewWordsToday(owner, Language, true, flagAt.Add(time.Minute)))
	again, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, stored, again, "setting No new words today twice is a no-op")

	// Undo clears the flag and restores the exact rows and positions.
	undoAt := flagAt.Add(2 * time.Minute)
	require.NoError(t, planStore.SetNoNewWordsToday(owner, Language, false, undoAt))
	restored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.False(t, restored.NoNewWordsToday)
	assert.Len(t, planNewWordEntries(restored), 3)
	for id, before := range original {
		entry := planEntryByID(t, restored, id)
		assert.True(t, entry.Active(), "every entry is active again")
		assert.Equal(t, before.Position, entry.Position, "undo restores the entry's original position")
		assert.Empty(t, entry.RemovedReason)
	}

	// Setting zero still toggles the flag harmlessly.
	other := h.Seeds().OtherOwner()
	require.NoError(t, settings.SetStudyNewWordsPerDay(other, Language, 0, now))
	_, err = planStore.EnsureStudyDayPlan(other, Language, now)
	require.NoError(t, err)
	require.NoError(t, planStore.SetNoNewWordsToday(other, Language, true, now.Add(time.Minute)))
	zero, err := planStore.GetStudyDayPlan(other, Language, "2026-11-25")
	require.NoError(t, err)
	assert.True(t, zero.NoNewWordsToday)
	require.NoError(t, planStore.SetNoNewWordsToday(other, Language, false, now.Add(2*time.Minute)))
	zero, err = planStore.GetStudyDayPlan(other, Language, "2026-11-25")
	require.NoError(t, err)
	assert.False(t, zero.NoNewWordsToday)
	assert.Empty(t, planNewWordEntries(zero), "setting zero holds no new words")

	// An undo on the next Study day leaves the old plan as it stands.
	require.NoError(t, planStore.SetNoNewWordsToday(owner, Language, true, undoAt.Add(time.Minute)))
	require.NoError(t, planStore.SetNoNewWordsToday(owner, Language, false, now.Add(24*time.Hour)))
	old, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.True(t, old.NoNewWordsToday, "next-day undo leaves the old plan's flag")
	for _, item := range planNewWordEntries(old) {
		if item.ID != shown.ID {
			assert.Equal(t, domain.StudyDayPlanRemovedSetting, item.RemovedReason)
		}
	}
}

func studyDayPlanForecastScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	settings, progressStore, productionStore := h.StudyLanguageSettings(), h.StudyProgress(), h.StudyProduction()
	dueReviewProgress(t, h, owner, now, "haus")
	weg := matureProductionPlanWord(t, h, owner, "weg")
	buch := matureProductionPlanWord(t, h, owner, "buch")
	tisch := matureProductionPlanWord(t, h, owner, "tisch")
	for _, word := range []domain.StudyProgress{weg, buch} {
		_, err := h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, now)
		require.NoError(t, err)
	}
	// weg has an overdue Production review still outstanding; buch has no
	// Production progress (a first attempt); tisch is excluded after its grade.
	for _, word := range []domain.StudyProgress{weg, tisch} {
		require.NoError(t, productionStore.RecordStudyProductionGrade(owner, domain.StudyProductionGradeRecord{
			ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
			ReviewedAt: now.Add(-2 * time.Hour), StudyDay: domain.StudyDay(now),
			After: domain.StudyMemory{
				State: domain.StudyStateReview, Due: now.Add(-time.Hour), Stability: 5,
				Difficulty: 5, ScheduledDays: 1, Reps: 1, LastReview: now.Add(-2 * time.Hour),
			},
		}))
	}
	_, err := h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, tisch.ID, domain.StudyProductionExclude, now)
	require.NoError(t, err)
	planStore := h.StudyDayPlan()
	forecast, err := planStore.StudyReviewForecast(owner, Language, now)
	require.NoError(t, err)
	assert.Equal(t, 2, forecast, "one recognition review and one eligible Production review")

	_, err = h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, weg.ID, domain.StudyProductionExclude, now.Add(time.Minute))
	require.NoError(t, err)
	forecast, err = planStore.StudyReviewForecast(owner, Language, now)
	require.NoError(t, err)
	assert.Equal(t, 1, forecast, "an excluded Production word is not forecast")

	_, err = h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, weg.ID, domain.StudyProductionInclude, now.Add(2*time.Minute))
	require.NoError(t, err)
	require.NoError(t, settings.SetStudyLanguageStatus(owner, Language, domain.StudyStatusPaused, now))
	forecast, err = planStore.StudyReviewForecast(owner, Language, now)
	require.NoError(t, err)
	assert.Equal(t, 1, forecast, "a Paused language forecasts no Production reviews")

	require.NoError(t, settings.SetStudyLanguageStatus(owner, Language, domain.StudyStatusMaintaining, now))
	forecast, err = planStore.StudyReviewForecast(owner, Language, now)
	require.NoError(t, err)
	assert.Equal(t, 2, forecast, "Maintaining forecasts Production reviews too")

	// No Production progress row yet means no Production review is forecast.
	progress, err := progressStore.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	production, err := productionStore.ListStudyProduction(owner, Language)
	require.NoError(t, err)
	assert.Len(t, progress, 4, "haus, weg, buch and tisch")
	assert.Len(t, production, 2, "weg and tisch have Production progress; first attempt buch does not")
}

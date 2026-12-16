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
	require.Error(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatus("asleep"), now))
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

func studyDayPlanSettingRaisesAfterStatusCycleScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	planStore, settings := h.StudyDayPlan(), h.StudyLanguageSettings()
	dueReviewProgress(t, h, owner, now, "weg")
	for _, lemma := range []string{"haus", "buch", "tisch", "kind", "wasser", "zeit", "tag", "jahr", "hand", "welt"} {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Equal(t, 10, planActiveNewWordCount(plan))

	// Start at 10, switch to Maintaining, lower to 5, resume Acquiring, then
	// raise to 10: the five status tombstones must not block the raise.
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusMaintaining, now.Add(time.Minute)))
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 0, planActiveNewWordCount(stored))
	for _, item := range planNewWordEntries(stored) {
		assert.Equal(t, domain.StudyDayPlanRemovedStatus, item.RemovedReason)
	}
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 5, now.Add(2*time.Minute)))
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusAcquiring, now.Add(3*time.Minute)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 5, planActiveNewWordCount(stored))
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 10, now.Add(4*time.Minute)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 10, planActiveNewWordCount(stored), "raising to ten refills the five status-tombstoned slots")
	assert.Len(t, planNewWordEntries(stored), 10, "no duplicate entry is created")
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

func studyDayPlanStatusReplanScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
	now := studyReportDay
	planStore, settings := h.StudyDayPlan(), h.StudyLanguageSettings()
	require.Error(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatus("asleep"), now))
	dueReviewProgress(t, h, owner, now, "weg")
	for _, lemma := range []string{"buch", "tisch"} {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 5, now))
	require.NoError(t, settings.SetStudyLanguagePriorities(owner, map[string]int{Language: 2}, now))
	reviewed := matureProductionPlanWord(t, h, owner, "review")
	_, err := h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, reviewed.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	require.NoError(t, h.StudyProduction().RecordStudyProductionGrade(owner, domain.StudyProductionGradeRecord{
		ProgressID: reviewed.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now.AddDate(0, 0, -3), StudyDay: domain.StudyDay(now.AddDate(0, 0, -3)),
		After: domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.Add(-time.Hour), Stability: 5,
			Difficulty: 5, ScheduledDays: 1, Reps: 1, LastReview: now.AddDate(0, 0, -3),
		},
	}))
	for _, lemma := range []string{"firsta", "firstb"} {
		word := matureProductionPlanWord(t, h, owner, lemma)
		_, err := h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, now)
		require.NoError(t, err)
	}
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	newWords := planNewWordEntries(plan)
	require.Len(t, newWords, 2)
	full := map[domain.StudyDayPlanItemKind]int{}
	for _, item := range plan.Items {
		full[item.Kind]++
	}
	require.Equal(t, 1, full[domain.StudyDayPlanReview])
	require.Equal(t, 1, full[domain.StudyDayPlanProductionReview])
	require.Equal(t, 2, full[domain.StudyDayPlanFirstProduction])
	review := planEntry(t, plan, "weg")
	shownNew, unshownNew := newWords[0], newWords[1]
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, plan.ID, shownNew.ID, now.Add(time.Minute)))
	shownFirst := planEntry(t, plan, "firsta")
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, plan.ID, shownFirst.ID, now.Add(time.Minute)))

	// Acquiring -> Maintaining: unshown new words leave with reason status;
	// shown entries, reviews and Production stay; setting and priority remain.
	maintainAt := now.Add(2 * time.Minute)
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusMaintaining, maintainAt))
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	statuses, err := settings.StudyLanguageStatuses(owner)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusMaintaining, domain.StudyStatusOf(statuses, Language))
	assert.Equal(t, domain.StudyDayPlanReview, planEntry(t, stored, "weg").Kind, "the recognition review is unchanged")
	stillReview := planEntry(t, stored, "weg")
	assert.Equal(t, review.Position, stillReview.Position, "reviews never move")
	stillShown := planEntry(t, stored, shownNew.Item.CanonicalLemma)
	assert.True(t, stillShown.Active(), "the shown new word stays")
	assert.Equal(t, shownNew.Position, stillShown.Position)
	removedNew := planEntry(t, stored, unshownNew.Item.CanonicalLemma)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, removedNew.RemovedReason)
	assert.True(t, maintainAt.Equal(removedNew.RemovedAt))
	assert.Equal(t, unshownNew.Position, removedNew.Position, "the tombstone keeps its position")
	assert.True(t, planEntry(t, stored, "review").Active(), "Production is unchanged by Maintaining")
	assert.True(t, planEntry(t, stored, "firsta").Active(), "a shown first attempt stays")
	value, err := settings.StudyNewWordsPerDay(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(5), value, "the status change keeps New words a day")
	positions, err := settings.StudyLanguagePriorities(owner)
	require.NoError(t, err)
	assert.Equal(t, 2, positions[Language], "the status change keeps priority")

	// Maintaining -> Acquiring: the status tombstone restores the same row
	// without duplicating it; Production stays.
	restoreAt := maintainAt.Add(time.Minute)
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusAcquiring, restoreAt))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Len(t, planNewWordEntries(stored), 2, "the restored row is reused, never duplicated")
	restoredNew := planEntry(t, stored, unshownNew.Item.CanonicalLemma)
	assert.True(t, restoredNew.Active(), "the ready status tombstone is restored")
	assert.Equal(t, unshownNew.ID, restoredNew.ID, "the same row returns")
	assert.True(t, planEntry(t, stored, "firstb").Active())

	// Acquiring -> Paused: unshown new words and unshown Production leave with
	// reason status; shown entries and reviews remain.
	pauseAt := restoreAt.Add(time.Minute)
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusPaused, pauseAt))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntry(t, stored, unshownNew.Item.CanonicalLemma).RemovedReason)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntry(t, stored, "review").RemovedReason)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntry(t, stored, "firstb").RemovedReason)
	assert.True(t, planEntry(t, stored, shownNew.Item.CanonicalLemma).Active(), "a shown new word stays")
	assert.True(t, planEntry(t, stored, "firsta").Active(), "a shown Production card stays")
	assert.True(t, planEntry(t, stored, "weg").Active(), "recognition reviews stay")

	// One more first-attempt candidate arrives while Paused.
	lateFirst := matureProductionPlanWord(t, h, owner, "firstc")
	_, err = h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, lateFirst.ID, domain.StudyProductionInclude, pauseAt.Add(time.Minute))
	require.NoError(t, err)
	// A due Production review for a word absent from the morning plan must not
	// be synthesised on unpausing.
	lateDue := matureProductionPlanWord(t, h, owner, "latedue")
	_, err = h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, lateDue.ID, domain.StudyProductionInclude, pauseAt.Add(time.Minute))
	require.NoError(t, err)
	require.NoError(t, h.StudyProduction().RecordStudyProductionGrade(owner, domain.StudyProductionGradeRecord{
		ProgressID: lateDue.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now.AddDate(0, 0, -3), StudyDay: domain.StudyDay(now.AddDate(0, 0, -3)),
		After: domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.Add(-time.Hour), Stability: 5,
			Difficulty: 5, ScheduledDays: 1, Reps: 1, LastReview: now.AddDate(0, 0, -3),
		},
	}))

	// Paused -> Maintaining: eligible Production entries restore, the unused
	// first-attempt slot fills, and no Production review is synthesised; no new
	// words are added under Maintaining.
	unpauseAt := pauseAt.Add(2 * time.Minute)
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusMaintaining, unpauseAt))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.True(t, planEntry(t, stored, "review").Active(), "the morning Production review restores")
	assert.True(t, planEntry(t, stored, "firstb").Active(), "the morning first attempt restores")
	assert.True(t, planEntry(t, stored, "firsta").Active())
	assert.True(t, planEntry(t, stored, "firstc").Active(), "an unused first-attempt slot fills from a ready candidate")
	assert.False(t, hasPlanEntryForLemma(stored, "latedue"), "no Production review is synthesised for a morning-absent word")
	for _, item := range planNewWordEntries(stored) {
		if item.ID == shownNew.ID {
			assert.True(t, item.Active(), "a shown new word stays")
			continue
		}
		assert.False(t, item.Active(), "Maintaining holds no active unshown new words")
	}
	assert.True(t, planEntry(t, stored, "weg").Active(), "recognition reviews stay")

	// Maintaining -> Paused -> Acquiring restores both Production and new
	// words, with the first-attempt cap respected.
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusPaused, unpauseAt.Add(time.Minute)))
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusAcquiring, unpauseAt.Add(2*time.Minute)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.True(t, planEntry(t, stored, "review").Active())
	assert.True(t, planEntry(t, stored, unshownNew.Item.CanonicalLemma).Active())
	assert.True(t, planEntry(t, stored, "firstb").Active())
	assert.True(t, planEntry(t, stored, "firstc").Active())
	var firstProductionCount int
	for _, item := range stored.Items {
		if item.Kind == domain.StudyDayPlanFirstProduction {
			firstProductionCount++
		}
	}
	assert.LessOrEqual(t, firstProductionCount, domain.FirstProductionsPerDay, "the first-attempt cap counts completed and tombstoned rows")
	assert.Len(t, planNewWordEntries(stored), 2, "new words restore without duplicates")

	// No new words today persists across status changes and stops restores and
	// additions under Acquiring.
	require.NoError(t, settings.SetStudyNewWordsPerDay(other, "it", 5, now))
	italian := []domain.StudyItem{studyWord("it", "casa", "NOUN"), studyWord("it", "sole", "NOUN")}
	for _, identity := range italian {
		readyNewWordCandidate(t, h, other, identity)
	}
	itPlan, err := planStore.EnsureStudyDayPlan(other, "it", now)
	require.NoError(t, err)
	require.Len(t, planNewWordEntries(itPlan), 2)
	require.NoError(t, planStore.SetNoNewWordsToday(other, "it", true, now.Add(time.Minute)))
	require.NoError(t, planStore.SetStudyStatusAndReplan(other, "it", domain.StudyStatusPaused, now.Add(2*time.Minute)))
	require.NoError(t, planStore.SetStudyStatusAndReplan(other, "it", domain.StudyStatusAcquiring, now.Add(3*time.Minute)))
	flagged, err := planStore.GetStudyDayPlan(other, "it", "2026-11-25")
	require.NoError(t, err)
	assert.True(t, flagged.NoNewWordsToday, "the status change does not clear the flag")
	assert.Equal(t, 0, planActiveNewWordCount(flagged), "the flag adds and restores no new words")
}

func hasPlanEntryForLemma(plan domain.StudyDayPlan, lemma string) bool {
	for _, item := range plan.Items {
		if item.Item.CanonicalLemma == lemma {
			return true
		}
	}
	return false
}

func studyDayPlanNoNewWordsTodayScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	planStore, settings := h.StudyDayPlan(), h.StudyLanguageSettings()
	require.Error(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatus("asleep"), now))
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

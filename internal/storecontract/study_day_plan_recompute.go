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
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 5, now))
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Equal(t, 5, planActiveNewWordCount(plan))
	var newWords []domain.StudyDayPlanItem
	for _, item := range planNewWordEntries(plan) {
		if item.Active() {
			newWords = append(newWords, item)
		}
	}
	require.Len(t, newWords, 5)
	shown := newWords[0]
	shownAt := now.Add(time.Minute)
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, plan.ID, shown.ID, shownAt))

	// A shown new word counts towards the setting and keeps its place when the
	// setting is lowered to zero: every unshown new word leaves from the end.
	lowerAt := now.Add(2 * time.Minute)
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 0, lowerAt))
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 1, planActiveNewWordCount(stored), "the shown entry counts and stays")
	byID := map[string]domain.StudyDayPlanItem{}
	for _, item := range stored.Items {
		byID[item.ID] = item
	}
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

	// Raising again changes nothing and restores no setting-tombstoned row.
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 5, lowerAt.Add(time.Minute)))
	raised, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 1, planActiveNewWordCount(raised), "raising restores nothing lowered that day")
	assert.Equal(t, stored.Items, raised.Items, "raising changes nothing in a plan that holds an entry")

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

func studyDayPlanSettingMarkedKnownUndoScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	planStore, settings, marks := h.StudyDayPlan(), h.StudyLanguageSettings(), h.StudyKnownMarks()
	lemmas := []string{"haus", "buch", "tisch", "kind", "wasser", "zeit", "tag", "jahr", "hand", "welt"}
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 10, now))
	for _, lemma := range lemmas {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Equal(t, 10, planActiveNewWordCount(plan))

	// Mark six new words known: their entries leave as marked-known tombstones,
	// leaving four active new words.
	markedWords := make([]domain.StudyItem, 0, 6)
	for _, lemma := range lemmas[:6] {
		markedWords = append(markedWords, planEntry(t, plan, lemma).Item)
	}
	marked, err := marks.MarkStudyWordsKnown(owner, Language, markedWords, domain.StudyKnownMarkRow, now.Add(time.Minute))
	require.NoError(t, err)
	require.Equal(t, 6, marked.Count)
	afterMark, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	require.Equal(t, 4, planActiveNewWordCount(afterMark))

	// Lowering from 10 to 0 removes every remaining active unshown new word.
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 0, now.Add(2*time.Minute)))
	lowered, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	require.Equal(t, 0, planActiveNewWordCount(lowered))
	for _, lemma := range lemmas[6:] {
		assert.Equal(t, domain.StudyDayPlanRemovedSetting, planEntry(t, lowered, lemma).RemovedReason)
	}

	// Undoing the mark brings six cards back: six active new words now exceed
	// the setting of zero.
	require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, marked.ID, now.Add(3*time.Minute)))
	restored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	require.Equal(t, 6, planActiveNewWordCount(restored), "Undo restores the six marked-known cards")
	for _, lemma := range lemmas[:6] {
		assert.True(t, planEntry(t, restored, lemma).Active())
	}

	// Saving the same value changes nothing and removes no restored card.
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 0, now.Add(4*time.Minute)))
	same, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, restored.Items, same.Items, "a same-value save is a no-op")
	assert.Equal(t, 6, planActiveNewWordCount(same))

	// Raising to a value still below the active count also changes nothing.
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 5, now.Add(5*time.Minute)))
	raised, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, restored.Items, raised.Items, "a raised save is a no-op")
	assert.Equal(t, 6, planActiveNewWordCount(raised))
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
	// raise to 10: resuming restores nothing today, and raising adds nothing to
	// a plan that holds entries.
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
	assert.Equal(t, 0, planActiveNewWordCount(stored), "resuming Acquiring restores no status tombstone today")
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 10, now.Add(4*time.Minute)))
	raised, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 0, planActiveNewWordCount(raised), "raising adds nothing to a held plan")
	assert.Equal(t, stored.Items, raised.Items, "raising changes nothing")
	assert.Len(t, planNewWordEntries(raised), 10, "no duplicate entry is created")
}

func studyDayPlanSettingTombstonesSurviveScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	planStore, settings := h.StudyDayPlan(), h.StudyLanguageSettings()
	for _, lemma := range []string{"haus", "buch", "tisch", "kind", "wasser"} {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 10, now))
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, planNewWordEntries(plan), 5)
	for i, entry := range planNewWordEntries(plan) {
		require.NoError(t, planStore.RemoveStudyDayPlanItem(owner, plan.ID, entry.ID, domain.StudyDayPlanRemovedSetting, now.Add(time.Duration(i+1)*time.Second)))
	}
	withTombstones, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	require.Len(t, withTombstones.Items, 5, "legacy setting tombstones keep their rows")
	assert.Equal(t, 0, planActiveNewWordCount(withTombstones))

	// Saving the same setting keeps the legacy tombstones removed and adds no
	// replacements, even though the plan is below the setting.
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 10, now.Add(10*time.Second)))
	same, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, withTombstones.Items, same.Items, "saving the same setting leaves legacy setting tombstones alone")
	assert.Equal(t, 0, planActiveNewWordCount(same))

	// Lowering leaves them alone too.
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 5, now.Add(20*time.Second)))
	lowered, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, withTombstones.Items, lowered.Items, "lowering leaves legacy setting tombstones alone")

	// More ready candidates arrive; the fixed plan cannot fill or restore the
	// slots the setting tombstones already cover.
	for _, lemma := range []string{"zeit", "tag", "jahr", "hand", "welt"} {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	fixed, err := planStore.EnsureStudyDayPlan(owner, Language, now.Add(30*time.Second))
	require.NoError(t, err)
	assert.Equal(t, withTombstones.Items, fixed.Items, "a plan that holds an entry never grows")
	assert.Equal(t, 0, planActiveNewWordCount(fixed))

	// Raising the setting restores nothing and adds no free slots.
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 20, now.Add(40*time.Second)))
	raised, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 0, planActiveNewWordCount(raised))
	assert.Equal(t, withTombstones.Items, raised.Items, "raising restores no legacy setting tombstone")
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
	owner := h.Seeds().Owner()
	now := studyReportDay
	planStore, settings := h.StudyDayPlan(), h.StudyLanguageSettings()
	require.Error(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatus("asleep"), now))
	dueReviewProgress(t, h, owner, now, "weg")
	for _, lemma := range []string{"buch", "tisch"} {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 5, now))

	// A status change with no plan records the status and makes no plan.
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusPaused, now))
	_, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.ErrorIs(t, err, domain.ErrNotFound, "a status change makes no plan")
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusAcquiring, now))

	reviewed := matureProductionPlanWord(t, h, owner, "review")
	_, err = h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, reviewed.ID, domain.StudyProductionInclude, now)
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
	// shown entries, reviews and Production stay; setting remains.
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
	maintained := stored

	// Maintaining -> Acquiring adds and restores nothing today: the status
	// tombstone stays and every entry keeps its position and state.
	restoreAt := maintainAt.Add(time.Minute)
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusAcquiring, restoreAt))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, maintained.Items, stored.Items, "moving back to Acquiring leaves today's plan unchanged")
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntry(t, stored, unshownNew.Item.CanonicalLemma).RemovedReason)
	assert.True(t, planEntry(t, stored, shownNew.Item.CanonicalLemma).Active())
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
	paused := stored

	// One more first-attempt candidate arrives while Paused.
	lateFirst := matureProductionPlanWord(t, h, owner, "firstc")
	_, err = h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, lateFirst.ID, domain.StudyProductionInclude, pauseAt.Add(time.Minute))
	require.NoError(t, err)
	// A due Production review for a word absent from the morning plan must not
	// be synthesised when returning from Paused.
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

	// Paused -> Maintaining restores nothing: the morning Production entries
	// stay tombstones, no first-attempt slot fills and no Production review is
	// synthesised.
	unpauseAt := pauseAt.Add(2 * time.Minute)
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusMaintaining, unpauseAt))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, paused.Items, stored.Items, "moving from Paused to Maintaining leaves today's plan unchanged")
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntry(t, stored, "review").RemovedReason)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntry(t, stored, "firstb").RemovedReason)
	assert.False(t, hasPlanEntryForLemma(stored, "firstc"), "an unused first-attempt slot does not fill")
	assert.False(t, hasPlanEntryForLemma(stored, "latedue"), "no Production review is synthesised for a morning-absent word")
	for _, item := range planNewWordEntries(stored) {
		if item.ID == shownNew.ID {
			assert.True(t, item.Active(), "a shown new word stays")
			continue
		}
		assert.False(t, item.Active(), "Maintaining holds no active unshown new words")
	}
	assert.True(t, planEntry(t, stored, "weg").Active(), "recognition reviews stay")
	maintainedAgain := stored

	// Maintaining -> Paused -> Acquiring restores nothing either; the plan
	// keeps its tombstones and adds no entry.
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusPaused, unpauseAt.Add(time.Minute)))
	pausedAgain, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, maintainedAgain.Items, pausedAgain.Items, "pausing again leaves today's plan unchanged")
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, Language, domain.StudyStatusAcquiring, unpauseAt.Add(2*time.Minute)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, pausedAgain.Items, stored.Items, "moving to Acquiring restores nothing today")
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntry(t, stored, "review").RemovedReason)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntry(t, stored, unshownNew.Item.CanonicalLemma).RemovedReason)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntry(t, stored, "firstb").RemovedReason)
	assert.True(t, planEntry(t, stored, "firsta").Active())
	assert.True(t, planEntry(t, stored, shownNew.Item.CanonicalLemma).Active())
	var firstProductionCount int
	for _, item := range stored.Items {
		if item.Kind == domain.StudyDayPlanFirstProduction {
			firstProductionCount++
		}
	}
	assert.Equal(t, 2, firstProductionCount, "no first-production entry is restored or added")
	assert.Len(t, planNewWordEntries(stored), 2, "new words restore without duplicates")
	assert.False(t, hasPlanEntryForLemma(stored, "firstc"))
	assert.False(t, hasPlanEntryForLemma(stored, "latedue"))

	// A zero-item plan is not amended by either status path, and a status path
	// with no plan makes none.
	emptyPlan, err := planStore.EnsureStudyDayPlan(owner, "it", now)
	require.NoError(t, err)
	require.Empty(t, emptyPlan.Items)
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, "it", domain.StudyStatusMaintaining, now.Add(time.Minute)))
	require.NoError(t, planStore.SetStudyStatusAndReplan(owner, "it", domain.StudyStatusAcquiring, now.Add(2*time.Minute)))
	afterEmpty, err := planStore.GetStudyDayPlan(owner, "it", "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, emptyPlan, afterEmpty, "a zero-item plan is not amended by a status change")
	require.NoError(t, settings.SetStudyLanguageStatus(owner, "fr", domain.StudyStatusPaused, now))
	_, err = planStore.GetStudyDayPlan(owner, "fr", "2026-11-25")
	require.ErrorIs(t, err, domain.ErrNotFound, "a standalone status change makes no plan")

	// The next Study day's plan follows the status left by the changes.
	nextPlan, err := planStore.EnsureStudyDayPlan(owner, Language, now.AddDate(0, 0, 1))
	require.NoError(t, err)
	assert.Equal(t, 2, planActiveNewWordCount(nextPlan), "the next plan takes new words under Acquiring")
}

func hasPlanEntryForLemma(plan domain.StudyDayPlan, lemma string) bool {
	for _, item := range plan.Items {
		if item.Item.CanonicalLemma == lemma {
			return true
		}
	}
	return false
}

func recordDueProductionReview(t *testing.T, h Harness, owner string, word domain.StudyProgress, now time.Time) {
	t.Helper()
	require.NoError(t, h.StudyProduction().RecordStudyProductionGrade(owner, domain.StudyProductionGradeRecord{
		ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now.AddDate(0, 0, -3), StudyDay: domain.StudyDay(now.AddDate(0, 0, -3)),
		After: domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.Add(-time.Hour), Stability: 5,
			Difficulty: 5, ScheduledDays: 1, Reps: 1, LastReview: now.AddDate(0, 0, -3),
		},
	}))
}

func studyDayPlanStandaloneStatusSetterScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	planStore, settings := h.StudyDayPlan(), h.StudyLanguageSettings()
	uniquePositions := func(plan domain.StudyDayPlan) {
		positions := map[int64]bool{}
		for _, item := range plan.Items {
			assert.False(t, positions[item.Position], "every plan entry keeps a unique position")
			positions[item.Position] = true
		}
	}

	// Build a mixed plan: a recognition review, three new words, a Production
	// review and a first Production attempt.
	dueReviewProgress(t, h, owner, now, "weg")
	for _, lemma := range []string{"buch", "tisch", "kind"} {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	require.NoError(t, settings.SetStudyNewWordsPerDay(owner, Language, 5, now))
	reviewed := matureProductionPlanWord(t, h, owner, "review")
	_, err := h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, reviewed.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	recordDueProductionReview(t, h, owner, reviewed, now)
	first := matureProductionPlanWord(t, h, owner, "firsta")
	_, err = h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, first.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Equal(t, domain.StudyDayPlanReview, planEntry(t, plan, "weg").Kind)
	require.Equal(t, domain.StudyDayPlanProductionReview, planEntry(t, plan, "review").Kind)
	require.Equal(t, domain.StudyDayPlanFirstProduction, planEntry(t, plan, "firsta").Kind)
	shownNew := planEntry(t, plan, "buch")
	require.Equal(t, domain.StudyDayPlanNewWord, shownNew.Kind)
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, plan.ID, shownNew.ID, now.Add(time.Minute)))
	before := map[string]int64{}
	productionBefore := map[string]int64{}
	for _, item := range plan.Items {
		before[item.ID] = item.Position
		if item.Kind == domain.StudyDayPlanProductionReview || item.Kind == domain.StudyDayPlanFirstProduction {
			productionBefore[item.ID] = item.Position
		}
	}
	require.NotEmpty(t, productionBefore)

	// Acquiring -> Maintaining through the standalone setter: unshown new words
	// leave with reason status, shown and Production entries stay, and the
	// active unshown Production entries are re-spread.
	maintainAt := now.Add(2 * time.Minute)
	require.NoError(t, settings.SetStudyLanguageStatus(owner, Language, domain.StudyStatusMaintaining, maintainAt))
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	statuses, err := settings.StudyLanguageStatuses(owner)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusMaintaining, statuses[Language])
	for _, lemma := range []string{"tisch", "kind"} {
		removed := planEntry(t, stored, lemma)
		assert.Equal(t, domain.StudyDayPlanRemovedStatus, removed.RemovedReason)
		assert.True(t, maintainAt.Equal(removed.RemovedAt))
		assert.Equal(t, before[removed.ID], removed.Position, "the removed entry keeps its position")
	}
	keptNew := planEntry(t, stored, "buch")
	assert.True(t, keptNew.Active(), "the shown new word stays")
	assert.Equal(t, before[keptNew.ID], keptNew.Position, "the shown new word keeps its position")
	reviewEntry := planEntry(t, stored, "weg")
	assert.True(t, reviewEntry.Active(), "the recognition review stays")
	assert.Equal(t, before[reviewEntry.ID], reviewEntry.Position, "recognition reviews never move")
	productionMoved := false
	for id, position := range productionBefore {
		got := planEntryByID(t, stored, id)
		assert.True(t, got.Active(), "Maintaining keeps Production entries")
		if got.Position != position {
			productionMoved = true
		}
	}
	assert.True(t, productionMoved, "a status removal re-spreads the active unshown Production entries")
	uniquePositions(stored)

	// Maintaining -> Acquiring through the standalone setter restores nothing.
	require.NoError(t, settings.SetStudyLanguageStatus(owner, Language, domain.StudyStatusAcquiring, maintainAt.Add(time.Minute)))
	back, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, stored.Items, back.Items, "moving back toward Acquiring restores nothing today")

	// Another learner's mixed plan goes Acquiring -> Paused through the
	// standalone setter: unshown new words and unshown Production entries
	// leave with reason status while shown entries and reviews stay.
	other := h.Seeds().OtherOwner()
	dueReviewProgress(t, h, other, now, "weg")
	for _, lemma := range []string{"buch", "tisch"} {
		readyNewWordCandidate(t, h, other, studyNoun(lemma))
	}
	require.NoError(t, settings.SetStudyNewWordsPerDay(other, Language, 5, now))
	otherReview := matureProductionPlanWord(t, h, other, "review")
	_, err = h.StudyProductionChoices().SetStudyProductionChoice(other, Language, otherReview.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	recordDueProductionReview(t, h, other, otherReview, now)
	otherFirstShown := matureProductionPlanWord(t, h, other, "firsta")
	_, err = h.StudyProductionChoices().SetStudyProductionChoice(other, Language, otherFirstShown.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	otherFirstRemoved := matureProductionPlanWord(t, h, other, "firstb")
	_, err = h.StudyProductionChoices().SetStudyProductionChoice(other, Language, otherFirstRemoved.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	otherPlan, err := planStore.EnsureStudyDayPlan(other, Language, now)
	require.NoError(t, err)
	require.Equal(t, domain.StudyDayPlanReview, planEntry(t, otherPlan, "weg").Kind)
	require.Equal(t, domain.StudyDayPlanNewWord, planEntry(t, otherPlan, "tisch").Kind)
	require.Equal(t, domain.StudyDayPlanProductionReview, planEntry(t, otherPlan, "review").Kind)
	require.Equal(t, domain.StudyDayPlanFirstProduction, planEntry(t, otherPlan, "firsta").Kind)
	require.Equal(t, domain.StudyDayPlanFirstProduction, planEntry(t, otherPlan, "firstb").Kind)
	shownWord := planEntry(t, otherPlan, "buch")
	require.NoError(t, planStore.ShowStudyDayPlanItem(other, otherPlan.ID, shownWord.ID, now.Add(time.Minute)))
	shownFirst := planEntry(t, otherPlan, "firsta")
	require.NoError(t, planStore.ShowStudyDayPlanItem(other, otherPlan.ID, shownFirst.ID, now.Add(time.Minute)))
	pauseAt := now.Add(4 * time.Minute)
	require.NoError(t, settings.SetStudyLanguageStatus(other, Language, domain.StudyStatusPaused, pauseAt))
	paused, err := planStore.GetStudyDayPlan(other, Language, "2026-11-25")
	require.NoError(t, err)
	statuses, err = settings.StudyLanguageStatuses(other)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusPaused, statuses[Language])
	for _, lemma := range []string{"tisch", "review", "firstb"} {
		removed := planEntry(t, paused, lemma)
		assert.Equal(t, domain.StudyDayPlanRemovedStatus, removed.RemovedReason)
		assert.True(t, pauseAt.Equal(removed.RemovedAt))
	}
	assert.True(t, planEntry(t, paused, "buch").Active(), "a shown new word stays")
	assert.True(t, planEntry(t, paused, "firsta").Active(), "a shown first Production attempt stays")
	assert.True(t, planEntry(t, paused, "weg").Active(), "a recognition review stays")
	uniquePositions(paused)

	// Paused -> Acquiring through the standalone setter adds nothing back.
	require.NoError(t, settings.SetStudyLanguageStatus(other, Language, domain.StudyStatusAcquiring, pauseAt.Add(time.Minute)))
	resumed, err := planStore.GetStudyDayPlan(other, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, paused.Items, resumed.Items, "moving back to Acquiring restores nothing today")

	// A missing plan is not created, and a zero-item plan is not amended.
	require.NoError(t, settings.SetStudyLanguageStatus(owner, "fr", domain.StudyStatusPaused, now))
	_, err = planStore.GetStudyDayPlan(owner, "fr", "2026-11-25")
	require.ErrorIs(t, err, domain.ErrNotFound, "a standalone status change makes no plan")
	emptyPlan, err := planStore.EnsureStudyDayPlan(owner, "it", now)
	require.NoError(t, err)
	require.Empty(t, emptyPlan.Items)
	require.NoError(t, settings.SetStudyLanguageStatus(owner, "it", domain.StudyStatusMaintaining, now.Add(time.Minute)))
	require.NoError(t, settings.SetStudyLanguageStatus(owner, "it", domain.StudyStatusPaused, now.Add(2*time.Minute)))
	afterEmpty, err := planStore.GetStudyDayPlan(owner, "it", "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, emptyPlan, afterEmpty, "a zero-item plan is untouched by a standalone status change")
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

// studyDayPlanForecastNoChoiceBandScenario covers the frequency path for a due
// Production review with no choice: the embedded German table puts koffer in
// the Production band (about Zipf 4.2) and zisterne below it (about 2.7).
func studyDayPlanForecastNoChoiceBandScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay
	productionStore := h.StudyProduction()
	koffer := matureProductionPlanWord(t, h, owner, "koffer")
	zisterne := matureProductionPlanWord(t, h, owner, "zisterne")
	// Both words have an overdue Production review still outstanding and no
	// Production choice.
	for _, word := range []domain.StudyProgress{koffer, zisterne} {
		require.NoError(t, productionStore.RecordStudyProductionGrade(owner, domain.StudyProductionGradeRecord{
			ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
			ReviewedAt: now.Add(-2 * time.Hour), StudyDay: domain.StudyDay(now),
			After: domain.StudyMemory{
				State: domain.StudyStateReview, Due: now.Add(-time.Hour), Stability: 5,
				Difficulty: 5, ScheduledDays: 1, Reps: 1, LastReview: now.Add(-2 * time.Hour),
			},
		}))
	}
	forecast, err := h.StudyDayPlan().StudyReviewForecast(owner, Language, now)
	require.NoError(t, err)
	assert.Equal(t, 1, forecast, "koffer is in the Production band and zisterne is below it")
}

//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"sort"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *studyHarness) postStatus(status domain.StudyStatus) int {
	s.t.Helper()
	response := s.post("/study/status", url.Values{"language": {"de"}, "status": {string(status)}})
	return response.Code
}

func activeNewWordIDsByPosition(plan domain.StudyDayPlan) []string {
	var items []domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord && item.Active() && item.ShownAt.IsZero() {
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Position < items[j].Position })
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}

func activeProductionIDsByPosition(plan domain.StudyDayPlan) []string {
	var items []domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if (item.Kind == domain.StudyDayPlanProductionReview || item.Kind == domain.StudyDayPlanFirstProduction) && item.Active() && item.ShownAt.IsZero() {
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Position < items[j].Position })
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}

func TestStudyStatusChangeReplansNewWordsAndLeavesShownAndReviews(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedReadyWords(10)
	now := s.clock.Now()
	s.seedReviewedWords(2)
	studyDay := domain.StudyDay(now)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	planBefore := s.dayPlan("de", studyDay)
	newWords := replanNewWordItems(planBefore)
	require.Len(t, newWords, 10)
	require.Len(t, replanReviewEntries(planBefore), 2)

	// Mark one new word shown; another is Discarded in its own §7 transaction.
	shownNew := newWords[0]
	require.NoError(t, s.store.ShowStudyDayPlanItem(s.ctx, s.owner.ID, planBefore.ID, shownNew.ID, now))
	discardedNew := newWords[1]
	var materialID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT id::text FROM study_material
 WHERE owner_id=$1 AND language='de' AND canonical_lemma=$2 AND state='ready' AND superseded_at IS NULL AND refresh_of_id IS NULL
 ORDER BY created_at LIMIT 1`, s.owner.ID, discardedNew.Item.CanonicalLemma).Scan(&materialID))
	var progressID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due)
VALUES ($1, 'de', $2, $3, $4, $5, 'legacy meaning', 'new', $6)
RETURNING id::text`, s.owner.ID, discardedNew.Item.CanonicalLemma, string(discardedNew.Item.UPOS), materialID, now.Add(-time.Hour), now.Add(24*time.Hour)).Scan(&progressID))
	_, err := s.store.DiscardStudyItem(s.ctx, s.owner.ID, domain.StudyDiscardRecord{
		ProgressID: progressID, MaterialID: materialID, ExpectedReps: 0, DiscardedAt: now,
	})
	require.NoError(t, err)
	planBefore = s.dayPlan("de", studyDay)
	require.Equal(t, domain.StudyDayPlanRemovedDiscarded, planEntryForID(t, planBefore, discardedNew.ID).RemovedReason)
	require.True(t, planEntryForID(t, planBefore, shownNew.ID).Active())
	require.False(t, planEntryForID(t, planBefore, shownNew.ID).ShownAt.IsZero())

	// Acquiring -> Maintaining: every other unshown new word leaves with reason
	// status. Shown, Discarded, reviews and positions stay.
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusMaintaining))
	maintained := s.dayPlan("de", studyDay)
	statuses, err := s.store.StudyLanguageStatuses(s.ctx, s.owner.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusMaintaining, statuses["de"])
	assertFixedEntriesKeepPlaces(t, planBefore, maintained)
	assertPlanPositionsUnique(t, maintained)
	removedStatus := 0
	for _, item := range replanNewWordItems(maintained) {
		switch item.ID {
		case shownNew.ID:
			assert.True(t, item.Active(), "a shown new word stays")
		case discardedNew.ID:
			assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, item.RemovedReason, "a Discarded tombstone keeps its reason")
		default:
			assert.Equal(t, domain.StudyDayPlanRemovedStatus, item.RemovedReason)
			assert.True(t, now.Equal(item.RemovedAt))
			assert.Equal(t, planEntryForID(t, planBefore, item.ID).Position, item.Position, "a status tombstone keeps its position")
			removedStatus++
		}
	}
	assert.Equal(t, 8, removedStatus)
	assert.Equal(t, 3, maintained.Remaining(), "two reviews and the shown new word remain")
	page := s.page()
	assert.Contains(t, page, "3 reviews left today.")
	assert.Contains(t, page, "This language is Maintaining, so Today's plan holds no new words.")

	// Maintaining -> Acquiring restores the status tombstones as the same rows,
	// up to the setting, re-spread around the fixed entries. The Discarded
	// tombstone stays out.
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusAcquiring))
	restored := s.dayPlan("de", studyDay)
	assertFixedEntriesKeepPlaces(t, planBefore, restored)
	assertPlanPositionsUnique(t, restored)
	assert.Equal(t, activeNewWordIDsByPosition(planBefore), activeNewWordIDsByPosition(restored), "restored new words keep their relative order")
	assert.Equal(t, 9, planNonRemovedNewWordCount(restored), "eight restored plus the shown new word")
	discarded := planEntryForID(t, restored, discardedNew.ID)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, discarded.RemovedReason, "a Discarded tombstone is never restored by status")
	assert.False(t, discarded.Active())
	identities := map[domain.StudyItem]bool{}
	for _, item := range replanNewWordItems(restored) {
		assert.False(t, identities[item.Item], "no duplicate new-word identity")
		identities[item.Item] = true
		if item.ID != discardedNew.ID {
			assert.True(t, item.Active(), "every other new word is active again")
		}
	}
	assert.Equal(t, 11, restored.Remaining(), "two reviews and nine active new words")
	assert.Contains(t, s.page(), "11 reviews left today.")

	// Acquiring -> Paused directly tombstones the unshown new words again, and
	// Paused -> Acquiring restores them; shown and Discarded stay unchanged.
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusPaused))
	paused := s.dayPlan("de", studyDay)
	assertFixedEntriesKeepPlaces(t, planBefore, paused)
	assertPlanPositionsUnique(t, paused)
	assert.Equal(t, 3, paused.Remaining())
	assert.Contains(t, s.page(), "3 reviews left today.")
	for _, item := range replanNewWordItems(paused) {
		switch item.ID {
		case shownNew.ID:
			assert.True(t, item.Active())
		case discardedNew.ID:
			assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, item.RemovedReason)
		default:
			assert.Equal(t, domain.StudyDayPlanRemovedStatus, item.RemovedReason)
		}
	}
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusAcquiring))
	again := s.dayPlan("de", studyDay)
	assertFixedEntriesKeepPlaces(t, planBefore, again)
	assertPlanPositionsUnique(t, again)
	assert.Equal(t, 11, again.Remaining())
	assert.Equal(t, activeNewWordIDsByPosition(restored), activeNewWordIDsByPosition(again))
	assert.Contains(t, s.page(), "11 reviews left today.")

	// Same status is a no-op on the plan.
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusAcquiring))
	assert.Equal(t, again, s.dayPlan("de", studyDay))
}

func planEntryForID(t *testing.T, plan domain.StudyDayPlan, id string) domain.StudyDayPlanItem {
	t.Helper()
	for _, item := range plan.Items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("plan has no entry %s", id)
	return domain.StudyDayPlanItem{}
}

func TestStudyStatusChangeRespectsNoNewWordsToday(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedReadyWords(10)
	now := s.clock.Now()
	s.seedReviewedWords(1)
	studyDay := domain.StudyDay(now)
	_, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "de", now)
	require.NoError(t, err)

	// Maintaining tombstones the unshown new words with reason status.
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusMaintaining))
	maintained := s.dayPlan("de", studyDay)
	require.Len(t, replanNewWordItems(maintained), 10)
	require.Equal(t, 0, planNonRemovedNewWordCount(maintained))

	// No new words today persists across status changes and restores none.
	require.Equal(t, http.StatusSeeOther, s.post("/study/no-new-words-today", url.Values{"language": {"de"}}).Code)
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusAcquiring))
	restored := s.dayPlan("de", studyDay)
	assert.True(t, restored.NoNewWordsToday)
	assert.Equal(t, 0, planNonRemovedNewWordCount(restored), "status Acquiring adds and restores no new words while the flag is set")
	assert.Equal(t, 1, restored.Remaining(), "the due review remains")
	assert.Contains(t, s.page(), "1 review left today.")
}

func TestStudyStatusChangeRestoresNoMoreThanNewWordsPerDay(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedReadyWords(10)
	now := s.clock.Now()
	s.seedReviewedWords(1)
	studyDay := domain.StudyDay(now)
	_, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "de", now)
	require.NoError(t, err)
	initial := s.dayPlan("de", studyDay)
	require.Len(t, replanNewWordItems(initial), 10)

	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusMaintaining))
	maintained := s.dayPlan("de", studyDay)
	var originalOrder []string
	for _, item := range maintained.Items {
		if item.Kind == domain.StudyDayPlanNewWord {
			originalOrder = append(originalOrder, item.ID)
		}
	}
	sort.Slice(originalOrder, func(i, j int) bool {
		return planEntryForID(t, maintained, originalOrder[i]).Position < planEntryForID(t, maintained, originalOrder[j]).Position
	})
	require.Len(t, originalOrder, 10)

	// Lower the setting while Maintaining: the setting is saved and the plan
	// stays as it is; restoring later takes only the new setting's count, in
	// original position order.
	response := s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"5"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	require.Equal(t, maintained, s.dayPlan("de", studyDay))
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusAcquiring))
	restored := s.dayPlan("de", studyDay)
	var activeIDs []string
	for _, item := range replanNewWordItems(restored) {
		if item.Active() {
			activeIDs = append(activeIDs, item.ID)
		}
	}
	assert.ElementsMatch(t, originalOrder[:5], activeIDs, "the earliest status tombstone rows restore up to the setting")
	assert.Len(t, replanNewWordItems(restored), 10, "no new identity is added above the setting")
	assert.Equal(t, 6, restored.Remaining(), "one review and five new words")
	assert.Contains(t, s.page(), "6 reviews left today.")
}

func TestStudyStatusChangeReplansProductionEntriesAndFirstAttempts(t *testing.T) {
	t.Parallel()
	lemmas := []string{"haus", "buch", "alpha", "beta", "gamma", "delta", "epsilon", "zeta", "late"}
	zipfs := map[string]float64{
		"haus": 4.2, "buch": 4.2, "alpha": 4.0, "beta": 4.0,
		"gamma": 4.8, "delta": 4.6, "epsilon": 4.4, "zeta": 4.2, "late": 4.2,
	}
	s := newPlanProductionHarness(t, lemmas, zipfs)
	now := s.clock.Now()
	studyDay := domain.StudyDay(now)
	morning := s.seedProductionWords("haus", "buch", "alpha", "beta")
	for _, word := range morning {
		_, err := s.store.SetStudyProductionChoice(s.ctx, s.owner.ID, "de", word.ID, domain.StudyProductionInclude, now)
		require.NoError(t, err)
	}
	s.makeRecognitionCardDue(morning["buch"].ID)
	s.seedDueProductionReview(morning["haus"], now.Add(-2*time.Hour))
	s.seedDueProductionReview(morning["buch"], now.Add(-time.Hour))
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))

	plan := s.dayPlan("de", studyDay)
	require.Len(t, plan.Items, 5)
	alpha := planEntryForLemmaKindMust(t, plan, "alpha", domain.StudyDayPlanFirstProduction)
	require.NoError(t, s.store.ShowStudyDayPlanItem(s.ctx, s.owner.ID, plan.ID, alpha.ID, now))
	plan = s.dayPlan("de", studyDay)
	reviewBefore := planEntryForLemmaKindMust(t, plan, "buch", domain.StudyDayPlanReview)

	// Acquiring -> Paused removes unshown Production entries with reason status;
	// the shown first attempt and the recognition review stay.
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusPaused))
	paused := s.dayPlan("de", studyDay)
	assertFixedEntriesKeepPlaces(t, plan, paused)
	assertPlanPositionsUnique(t, paused)
	assert.Equal(t, 2, paused.Remaining(), "the recognition review and the shown first attempt remain")
	assert.Contains(t, s.page(), "2 reviews left today.")
	hausReview := planEntryForLemmaKindMust(t, paused, "haus", domain.StudyDayPlanProductionReview)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, hausReview.RemovedReason)
	buchReview := planEntryForLemmaKindMust(t, paused, "buch", domain.StudyDayPlanProductionReview)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, buchReview.RemovedReason)
	beta := planEntryForLemmaKindMust(t, paused, "beta", domain.StudyDayPlanFirstProduction)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, beta.RemovedReason)
	assert.True(t, planEntryForLemmaKindMust(t, paused, "alpha", domain.StudyDayPlanFirstProduction).Active())

	// While Paused: exclude haus, add four first-attempt candidates and a due
	// Production review for a word absent from the morning plan.
	_, err := s.store.SetStudyProductionChoice(s.ctx, s.owner.ID, "de", morning["haus"].ID, domain.StudyProductionExclude, now.Add(time.Minute))
	require.NoError(t, err)
	extra := s.seedProductionWords("gamma", "delta", "epsilon", "zeta", "late")
	for _, lemma := range []string{"gamma", "delta", "epsilon", "zeta", "late"} {
		_, err := s.store.SetStudyProductionChoice(s.ctx, s.owner.ID, "de", extra[lemma].ID, domain.StudyProductionInclude, now.Add(time.Minute))
		require.NoError(t, err)
	}
	s.seedDueProductionReview(extra["late"], now.Add(-time.Hour))

	// Paused -> Maintaining restores eligible morning Production entries, fills
	// unused first-attempt slots up to five, and does not synthesise a
	// Production review for the morning-absent word.
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusMaintaining))
	maintained := s.dayPlan("de", studyDay)
	assertFixedEntriesKeepPlaces(t, plan, maintained)
	assertPlanPositionsUnique(t, maintained)
	assert.Equal(t, 1, activeItemCount(maintained, domain.StudyDayPlanProductionReview), "only the morning review restores")
	buchRestored := planEntryForLemmaKindMust(t, maintained, "buch", domain.StudyDayPlanProductionReview)
	assert.True(t, buchRestored.Active())
	assert.Equal(t, reviewBefore.Position, planEntryForLemmaKindMust(t, maintained, "buch", domain.StudyDayPlanReview).Position)
	hausExcluded := planEntryForLemmaKindMust(t, maintained, "haus", domain.StudyDayPlanProductionReview)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, hausExcluded.RemovedReason, "an excluded word's status entry is not restored")
	betaRestored := planEntryForLemmaKindMust(t, maintained, "beta", domain.StudyDayPlanFirstProduction)
	assert.True(t, betaRestored.Active())
	assert.Equal(t, beta.ID, betaRestored.ID, "the morning first attempt restores")
	assert.Equal(t, 5, maintainedItemCount(t, maintained, domain.StudyDayPlanFirstProduction), "first attempts cap at five counting active and tombstoned rows")
	for _, lemma := range []string{"gamma", "delta", "epsilon"} {
		added := planEntryForLemmaKindMust(t, maintained, lemma, domain.StudyDayPlanFirstProduction)
		assert.True(t, added.Active(), "the highest-frequency ready candidates fill the unused slots")
	}
	_, hasZeta := planItemForLemmaKind(maintained, "zeta", domain.StudyDayPlanFirstProduction)
	assert.False(t, hasZeta, "no sixth first attempt is added")
	for _, item := range maintained.Items {
		assert.NotEqual(t, "late", item.Item.CanonicalLemma, "no Production review is synthesised for a morning-absent word")
	}
	assert.Equal(t, 7, maintained.Remaining())
	assert.Contains(t, s.page(), "7 reviews left today.")

	// Maintaining -> Paused -> Acquiring restores the Production entries again
	// and keeps the cap and exclusions.
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusPaused))
	pausedAgain := s.dayPlan("de", studyDay)
	assertPlanPositionsUnique(t, pausedAgain)
	assert.Equal(t, 2, pausedAgain.Remaining())
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusAcquiring))
	acquired := s.dayPlan("de", studyDay)
	assertFixedEntriesKeepPlaces(t, plan, acquired)
	assertPlanPositionsUnique(t, acquired)
	assert.Equal(t, 7, acquired.Remaining())
	assert.Equal(t, 5, maintainedItemCount(t, acquired, domain.StudyDayPlanFirstProduction))
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntryForLemmaKindMust(t, acquired, "haus", domain.StudyDayPlanProductionReview).RemovedReason)
	assert.True(t, planEntryForLemmaKindMust(t, acquired, "buch", domain.StudyDayPlanProductionReview).Active())
	for _, lemma := range []string{"gamma", "delta", "epsilon"} {
		assert.True(t, planEntryForLemmaKindMust(t, acquired, lemma, domain.StudyDayPlanFirstProduction).Active())
	}
	_, hasZeta = planItemForLemmaKind(acquired, "zeta", domain.StudyDayPlanFirstProduction)
	assert.False(t, hasZeta)
	for _, item := range acquired.Items {
		assert.NotEqual(t, "late", item.Item.CanonicalLemma)
	}
	assert.Equal(t, activeProductionIDsByPosition(maintained), activeProductionIDsByPosition(acquired), "restored Production entries keep their relative order")
	assert.Contains(t, s.page(), "7 reviews left today.")
}

func planEntryForLemmaKindMust(t *testing.T, plan domain.StudyDayPlan, lemma string, kind domain.StudyDayPlanItemKind) domain.StudyDayPlanItem {
	t.Helper()
	item, ok := planItemForLemmaKind(plan, lemma, kind)
	require.True(t, ok, "plan holds %s for %s", kind, lemma)
	return item
}

func maintainedItemCount(t *testing.T, plan domain.StudyDayPlan, kind domain.StudyDayPlanItemKind) int {
	t.Helper()
	count := 0
	for _, item := range plan.Items {
		if item.Kind == kind {
			count++
		}
	}
	return count
}

func activeItemCount(plan domain.StudyDayPlan, kind domain.StudyDayPlanItemKind) int {
	count := 0
	for _, item := range plan.Items {
		if item.Kind == kind && item.Active() {
			count++
		}
	}
	return count
}

func TestStudyStatusChangeRestoresSettingTombstonesAfterFlagCleared(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedReadyWords(10)
	now := s.clock.Now()
	s.seedReviewedWords(1)
	studyDay := domain.StudyDay(now)
	_, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "de", now)
	require.NoError(t, err)
	original := s.dayPlan("de", studyDay)
	newWords := replanNewWordItems(original)
	require.Len(t, newWords, 10)

	// Flag under Acquiring tombstones the new words with reason setting.
	require.Equal(t, http.StatusSeeOther, s.post("/study/no-new-words-today", url.Values{"language": {"de"}}).Code)
	flagged := s.dayPlan("de", studyDay)
	for _, id := range replanNewWordItems(flagged) {
		assert.Equal(t, domain.StudyDayPlanRemovedSetting, id.RemovedReason)
	}
	// Switching to Maintaining leaves the setting tombstones; undoing the flag
	// under Maintaining clears it but restores nothing yet.
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusMaintaining))
	require.Equal(t, http.StatusSeeOther, s.post("/study/no-new-words-today/undo", url.Values{"language": {"de"}}).Code)
	cleared := s.dayPlan("de", studyDay)
	assert.False(t, cleared.NoNewWordsToday)
	assert.Equal(t, 0, planNonRemovedNewWordCount(cleared))

	// Switching back to Acquiring restores the exact original rows from the
	// loader, with no duplicated identities.
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusAcquiring))
	restored := s.dayPlan("de", studyDay)
	require.Len(t, replanNewWordItems(restored), 10)
	seen := map[domain.StudyItem]bool{}
	for _, item := range replanNewWordItems(restored) {
		assert.True(t, item.Active())
		assert.False(t, seen[item.Item], "no duplicate new-word identity")
		seen[item.Item] = true
	}
	assert.Equal(t, 11, restored.Remaining(), "ten restored new words and one review")
	assert.Contains(t, s.page(), "11 reviews left today.")
}

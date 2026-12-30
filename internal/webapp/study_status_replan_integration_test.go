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

func (s *studyHarness) postStatus(status domain.StudyStatus) int {
	s.t.Helper()
	response := s.post("/study/status", url.Values{"language": {"de"}, "status": {string(status)}})
	return response.Code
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

	// Maintaining -> Acquiring changes nothing today: the status tombstone
	// stays as the same row, nothing returns and no new word is added. The
	// Discarded tombstone stays out.
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusAcquiring))
	acquiring := s.dayPlan("de", studyDay)
	assertFixedEntriesKeepPlaces(t, planBefore, acquiring)
	assertPlanPositionsUnique(t, acquiring)
	assert.Equal(t, maintained.Items, acquiring.Items, "moving back to Acquiring leaves today's plan unchanged")
	assert.Equal(t, 3, acquiring.Remaining(), "two reviews and the shown new word remain")
	assert.Contains(t, s.page(), "3 reviews left today.")

	// Acquiring -> Paused directly leaves today's plan unchanged too, as the
	// unshown new words are already status tombstones, and Paused -> Acquiring
	// restores nothing; shown and Discarded stay unchanged.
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
	assert.Equal(t, 3, again.Remaining())
	assert.Equal(t, paused.Items, again.Items, "Paused to Acquiring restores nothing that day")
	assert.Contains(t, s.page(), "3 reviews left today.")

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

func TestStudyStatusMoveBackAddsNothingAndNextDayFollowsStatus(t *testing.T) {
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

	// Acquiring -> Maintaining tombstones every unshown new word.
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusMaintaining))
	maintained := s.dayPlan("de", studyDay)
	require.Len(t, replanNewWordItems(maintained), 10)
	for _, item := range replanNewWordItems(maintained) {
		assert.Equal(t, domain.StudyDayPlanRemovedStatus, item.RemovedReason)
	}
	assert.Equal(t, 1, maintained.Remaining(), "only the recognition review remains")

	// Lower the setting while Maintaining: the setting is saved and the plan
	// stays as it is.
	response := s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"5"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, maintained, s.dayPlan("de", studyDay))

	// Maintaining -> Acquiring restores nothing that day and adds no new word:
	// the status tombstones stay and the plan is unchanged.
	response = s.post("/study/status", url.Values{"language": {"de"}, "status": {"acquiring"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=status-next-day", response.Header().Get("Location"))
	restored := s.dayPlan("de", studyDay)
	assert.Equal(t, maintained, restored, "moving back to Acquiring leaves today's plan unchanged")
	assert.Equal(t, 1, restored.Remaining(), "one review and no new words")
	details := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	assert.Contains(t, details, "German is now Acquiring. New cards start with your next Study day.")

	// The next Study day's plan follows the saved setting and new status.
	s.clock.Set(now.Add(24 * time.Hour))
	s.clearTodayPlan()
	next, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Len(t, replanNewWordItems(next), 5, "the next day's plan takes the saved setting under Acquiring")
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

	// Paused -> Maintaining restores nothing: the morning Production entries
	// stay status tombstones, no unused first-attempt slot fills, and no
	// Production review is synthesised for the morning-absent word.
	paused = s.dayPlan("de", studyDay)
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusMaintaining))
	maintained := s.dayPlan("de", studyDay)
	assertFixedEntriesKeepPlaces(t, plan, maintained)
	assertPlanPositionsUnique(t, maintained)
	assert.Equal(t, paused.Items, maintained.Items, "moving from Paused to Maintaining leaves today's plan unchanged")
	assert.Equal(t, 0, activeItemCount(maintained, domain.StudyDayPlanProductionReview), "no Production review returns")
	buchRemoved := planEntryForLemmaKindMust(t, maintained, "buch", domain.StudyDayPlanProductionReview)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, buchRemoved.RemovedReason)
	hausRemoved := planEntryForLemmaKindMust(t, maintained, "haus", domain.StudyDayPlanProductionReview)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, hausRemoved.RemovedReason, "an excluded word's status entry stays out")
	betaRemoved := planEntryForLemmaKindMust(t, maintained, "beta", domain.StudyDayPlanFirstProduction)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, betaRemoved.RemovedReason)
	assert.True(t, planEntryForLemmaKindMust(t, maintained, "alpha", domain.StudyDayPlanFirstProduction).Active())
	assert.Equal(t, 2, maintained.Remaining(), "the recognition review and the shown first attempt remain")
	assert.Contains(t, s.page(), "2 reviews left today.")
	for _, lemma := range []string{"firstc", "gamma", "delta", "epsilon", "zeta"} {
		_, has := planItemForLemmaKind(maintained, lemma, domain.StudyDayPlanFirstProduction)
		assert.False(t, has, "no first-attempt candidate fills a slot")
	}
	for _, item := range maintained.Items {
		assert.NotEqual(t, "late", item.Item.CanonicalLemma, "no Production review is synthesised for a morning-absent word")
	}

	// Maintaining -> Paused -> Acquiring restores nothing either; the plan
	// keeps its tombstones and adds no entry.
	beforeSecondPause := s.dayPlan("de", studyDay)
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusPaused))
	pausedAgain := s.dayPlan("de", studyDay)
	assertPlanPositionsUnique(t, pausedAgain)
	require.Equal(t, beforeSecondPause.Items, pausedAgain.Items, "pausing again leaves today's plan unchanged")
	require.Equal(t, http.StatusSeeOther, s.postStatus(domain.StudyStatusAcquiring))
	acquired := s.dayPlan("de", studyDay)
	assertFixedEntriesKeepPlaces(t, plan, acquired)
	assertPlanPositionsUnique(t, acquired)
	assert.Equal(t, pausedAgain.Items, acquired.Items, "Paused to Acquiring restores nothing today")
	assert.Equal(t, 2, acquired.Remaining())
	assert.Equal(t, 0, activeItemCount(acquired, domain.StudyDayPlanProductionReview))
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntryForLemmaKindMust(t, acquired, "haus", domain.StudyDayPlanProductionReview).RemovedReason)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntryForLemmaKindMust(t, acquired, "buch", domain.StudyDayPlanProductionReview).RemovedReason)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntryForLemmaKindMust(t, acquired, "beta", domain.StudyDayPlanFirstProduction).RemovedReason)
	assert.True(t, planEntryForLemmaKindMust(t, acquired, "alpha", domain.StudyDayPlanFirstProduction).Active())
	for _, lemma := range []string{"gamma", "delta", "epsilon", "zeta"} {
		_, has := planItemForLemmaKind(acquired, lemma, domain.StudyDayPlanFirstProduction)
		assert.False(t, has, "no first-attempt candidate is added")
	}
	for _, item := range acquired.Items {
		assert.NotEqual(t, "late", item.Item.CanonicalLemma)
	}
	assert.Contains(t, s.page(), "2 reviews left today.")
}

func planEntryForLemmaKindMust(t *testing.T, plan domain.StudyDayPlan, lemma string, kind domain.StudyDayPlanItemKind) domain.StudyDayPlanItem {
	t.Helper()
	item, ok := planItemForLemmaKind(plan, lemma, kind)
	require.True(t, ok, "plan holds %s for %s", kind, lemma)
	return item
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

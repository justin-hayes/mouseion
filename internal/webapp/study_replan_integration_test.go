//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func replanPlanItem(t *testing.T, plan domain.StudyDayPlan, id string) domain.StudyDayPlanItem {
	t.Helper()
	for _, item := range plan.Items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("plan has no entry %s", id)
	return domain.StudyDayPlanItem{}
}

func replanNewWordItems(plan domain.StudyDayPlan) []domain.StudyDayPlanItem {
	var items []domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord {
			items = append(items, item)
		}
	}
	return items
}

func replanActiveNewWordItems(plan domain.StudyDayPlan) []domain.StudyDayPlanItem {
	var items []domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord && item.Active() {
			items = append(items, item)
		}
	}
	return items
}

func planNonRemovedNewWordCount(plan domain.StudyDayPlan) int {
	count := 0
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord && item.RemovedAt.IsZero() {
			count++
		}
	}
	return count
}

func replanReviewEntries(plan domain.StudyDayPlan) []domain.StudyDayPlanItem {
	var items []domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanReview {
			items = append(items, item)
		}
	}
	return items
}

func replanShownEntries(plan domain.StudyDayPlan) []domain.StudyDayPlanItem {
	var items []domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if !item.ShownAt.IsZero() {
			items = append(items, item)
		}
	}
	return items
}

func assertFixedEntriesKeepPlaces(t *testing.T, before, after domain.StudyDayPlan) {
	t.Helper()
	for _, item := range replanReviewEntries(before) {
		got := replanPlanItem(t, after, item.ID)
		assert.Equal(t, item.Position, got.Position, "review %s keeps its position", item.Item.CanonicalLemma)
		assert.Equal(t, item.Kind, got.Kind)
	}
	for _, item := range replanShownEntries(before) {
		got := replanPlanItem(t, after, item.ID)
		assert.Equal(t, item.Position, got.Position, "shown entry %s keeps its position", item.Item.CanonicalLemma)
	}
}

func assertPlanPositionsUnique(t *testing.T, plan domain.StudyDayPlan) {
	t.Helper()
	seen := map[int64]bool{}
	for _, item := range plan.Items {
		assert.False(t, seen[item.Position], "position %d is unique", item.Position)
		seen[item.Position] = true
	}
}

// newReplanHarness prepares ready new words, three due reviews and two
// first-production entries so a re-spread moves both new-word and Production
// entries while reviews and shown entries stay fixed.
func newReplanHarness(t *testing.T) *studyHarness {
	t.Helper()
	s := newStudyHarness(t)
	s.seedReadyWords(20)
	s.seedReviewedWords(3)
	table := aboveFloor(studyWindowWords...)
	for _, lemma := range []string{"haustier", "fenster"} {
		table[lemma] = 4.2
	}
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": table}))
	s.seedBook("production",
		testutil.CorpusWord{Lemma: "haustier", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "fenster", UPOS: "NOUN", Occurrences: 1})
	s.seedProductionWords("haustier", "fenster")
	return s
}

func assertUnshownEntryMoved(t *testing.T, before, after domain.StudyDayPlan, label string) {
	t.Helper()
	afterByID := map[string]domain.StudyDayPlanItem{}
	for _, item := range after.Items {
		afterByID[item.ID] = item
	}
	moved := false
	for _, item := range before.Items {
		if item.Kind == domain.StudyDayPlanReview || !item.ShownAt.IsZero() || item.ReturnsAfter != nil ||
			!item.CompletedAt.IsZero() || !item.RemovedAt.IsZero() {
			continue
		}
		next, ok := afterByID[item.ID]
		if ok && next.Active() && next.ShownAt.IsZero() && next.Position != item.Position {
			moved = true
		}
	}
	assert.True(t, moved, label)
}

func TestStudyNewWordsPerDayMidDayChangeRePlansUnshownEntries(t *testing.T) {
	t.Parallel()
	s := newReplanHarness(t)
	studyDay := domain.StudyDay(s.clock.Now())

	page := s.page()
	require.Equal(t, http.StatusSeeOther, s.gradePlanCard(page).Code)
	page = s.page()
	require.Contains(t, page, "No new words today", "the session header carries the control")
	require.Contains(t, page, `id="study-forecast"`)
	require.Contains(t, page, "reviews tomorrow")
	beforeRaise := s.dayPlan("de", studyDay)
	require.NotEmpty(t, replanShownEntries(beforeRaise), "the served new word is marked shown")

	// Raise New words a day from 10 to 20: the plan adds ready candidates and
	// re-spreads, while reviews and the shown entry never move.
	response := s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"20"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=new-words-per-day", response.Header().Get("Location"))
	saved, err := s.store.StudyNewWordsPerDay(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(20), saved)
	raised := s.dayPlan("de", studyDay)
	assert.Equal(t, 20, planNonRemovedNewWordCount(raised), "raising fills the plan up to the setting")
	assertFixedEntriesKeepPlaces(t, beforeRaise, raised)
	assertPlanPositionsUnique(t, raised)
	newIdentities := map[domain.StudyItem]bool{}
	for _, item := range raised.Items {
		if item.Kind == domain.StudyDayPlanNewWord && item.RemovedAt.IsZero() {
			assert.False(t, newIdentities[item.Item], "raising creates no duplicate identity")
			newIdentities[item.Item] = true
		}
	}
	beforePositions := map[string]int64{}
	for _, item := range replanActiveNewWordItems(beforeRaise) {
		beforePositions[item.ID] = item.Position
	}
	moved := false
	for _, item := range replanActiveNewWordItems(raised) {
		if old, ok := beforePositions[item.ID]; ok && item.ShownAt.IsZero() && item.Position != old {
			moved = true
		}
	}
	assert.True(t, moved, "the unshown part is re-spread")

	// Lower New words a day to 5: unshown entries leave from the end with
	// reason setting, and the shown entry counts towards the setting.
	beforeLower := raised
	var unshown []domain.StudyDayPlanItem
	for _, item := range replanActiveNewWordItems(beforeLower) {
		if item.ShownAt.IsZero() {
			unshown = append(unshown, item)
		}
	}
	sort.Slice(unshown, func(i, j int) bool { return unshown[i].Position > unshown[j].Position })
	require.GreaterOrEqual(t, len(unshown), 15)
	expectedRemoved := map[string]bool{}
	for _, item := range unshown[:15] {
		expectedRemoved[item.ID] = true
	}
	response = s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"5"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	lowered := s.dayPlan("de", studyDay)
	assert.Equal(t, 5, planNonRemovedNewWordCount(lowered), "lowering removes unshown entries to the setting")
	assertFixedEntriesKeepPlaces(t, beforeLower, lowered)
	assertPlanPositionsUnique(t, lowered)
	assertUnshownEntryMoved(t, beforeLower, lowered, "lowering re-spreads the remaining unshown entries")
	removed := 0
	for _, item := range replanNewWordItems(lowered) {
		if item.RemovedAt.IsZero() {
			continue
		}
		removed++
		assert.True(t, expectedRemoved[item.ID], "entries leave from the end")
		assert.Equal(t, domain.StudyDayPlanRemovedSetting, item.RemovedReason)
		assert.Equal(t, replanPlanItem(t, beforeLower, item.ID).Position, item.Position, "removal keeps its position")
	}
	assert.Equal(t, 15, removed)
	assert.Contains(t, s.page(), fmt.Sprintf("%d reviews left today.", lowered.Remaining()))
}

func TestStudyNoNewWordsTodayAndUndoRePlanTheRestOfTheDay(t *testing.T) {
	t.Parallel()
	s := newReplanHarness(t)
	studyDay := domain.StudyDay(s.clock.Now())

	page := s.page()
	require.Equal(t, http.StatusSeeOther, s.gradePlanCard(page).Code)
	page = s.page()
	require.Contains(t, page, "No new words today", "the session header carries the control")
	before := s.dayPlan("de", studyDay)
	require.NotEmpty(t, replanShownEntries(before))

	response := s.post("/study/no-new-words-today", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study?no-new-words-today=1", response.Header().Get("Location"))
	flagged := s.dayPlan("de", studyDay)
	assert.True(t, flagged.NoNewWordsToday)
	assertFixedEntriesKeepPlaces(t, before, flagged)
	assertPlanPositionsUnique(t, flagged)
	assertUnshownEntryMoved(t, before, flagged, "No new words today re-spreads the remaining unshown entries")
	var removedIDs []string
	for _, item := range replanNewWordItems(flagged) {
		if item.RemovedAt.IsZero() {
			continue
		}
		removedIDs = append(removedIDs, item.ID)
		assert.Equal(t, domain.StudyDayPlanRemovedSetting, item.RemovedReason)
		assert.True(t, item.ShownAt.IsZero(), "only unshown new words leave")
		assert.Equal(t, replanPlanItem(t, before, item.ID).Position, item.Position)
	}
	require.NotEmpty(t, removedIDs)
	assert.Less(t, flagged.Remaining(), before.Remaining(), "N left drops")
	pageAfterFlag := s.page()
	assert.Contains(t, pageAfterFlag, `action="/study/no-new-words-today/undo"`)
	assert.Contains(t, pageAfterFlag, "Undo No new words today")
	assert.Contains(t, pageAfterFlag, fmt.Sprintf("%d reviews left today.", flagged.Remaining()))

	response = s.post("/study/no-new-words-today/undo", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study", response.Header().Get("Location"))
	restored := s.dayPlan("de", studyDay)
	assert.False(t, restored.NoNewWordsToday)
	assertFixedEntriesKeepPlaces(t, before, restored)
	assertPlanPositionsUnique(t, restored)
	assertUnshownEntryMoved(t, flagged, restored, "undo re-spreads the unshown entries")
	assert.Len(t, restored.Items, len(before.Items))
	for _, id := range removedIDs {
		entry := replanPlanItem(t, restored, id)
		assert.True(t, entry.Active(), "undo restores the same entry")
		assert.Empty(t, entry.RemovedReason)
	}
	assert.Empty(t, planItemRemoved(restored))

	// Forged CSRF, signed-out and foreign-language posts record nothing.
	planBeforeRefused := restored
	assert.Equal(t, http.StatusForbidden, s.rawPost("/study/no-new-words-today", url.Values{
		"csrf_token": {"forged"}, "language": {"de"},
	}).Code)
	assert.Equal(t, http.StatusNotFound, s.post("/study/no-new-words-today", url.Values{"language": {"la"}}).Code)
	assert.Equal(t, http.StatusNotFound, s.post("/study/no-new-words-today", url.Values{"language": {"fr"}}).Code)
	assert.Equal(t, planBeforeRefused, s.dayPlan("de", studyDay))
}

func TestStudyNewWordsPerDayDoesNotReplaceADiscardedNewWord(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedReadyWords(20)
	studyDay := domain.StudyDay(s.clock.Now())
	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	discarded := s.dayPlan("de", studyDay)
	require.Len(t, replanNewWordItems(discarded), 10, "the default setting planned ten new words")
	removed := 0
	for _, item := range replanNewWordItems(discarded) {
		if item.Item.CanonicalLemma == card.CanonicalLemma {
			assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, item.RemovedReason)
			removed++
		}
	}
	require.Equal(t, 1, removed)

	// Saving the same setting again does not replace the Discarded word.
	require.Equal(t, http.StatusSeeOther, s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"10"}}).Code)
	same := s.dayPlan("de", studyDay)
	assert.Len(t, replanNewWordItems(same), 10, "a Discarded new word still occupies its setting slot")
	removed = 0
	for _, item := range replanNewWordItems(same) {
		if item.Item.CanonicalLemma == card.CanonicalLemma {
			assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, item.RemovedReason)
			removed++
		}
	}
	assert.Equal(t, 1, removed)

	// Raising to 20 adds the next ten ready candidates, not a replacement for
	// the Discarded slot.
	require.Equal(t, http.StatusSeeOther, s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"20"}}).Code)
	raised := s.dayPlan("de", studyDay)
	assert.Len(t, replanNewWordItems(raised), 20)
	identities := map[domain.StudyItem]bool{}
	for _, item := range replanNewWordItems(raised) {
		assert.False(t, identities[item.Item], "raising creates no duplicate identity")
		identities[item.Item] = true
		if item.Item.CanonicalLemma == card.CanonicalLemma {
			assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, item.RemovedReason)
		}
	}
}

func (s *studyHarness) rawPost(path string, form url.Values) *httptest.ResponseRecorder {
	s.t.Helper()
	return perform(s.t, s.h, http.MethodPost, path, form, s.cookies)
}

func TestStudyNoNewWordsTodayWithSettingZeroAndCrossingFive(t *testing.T) {
	t.Parallel()
	t.Run("setting zero still toggles the flag harmlessly", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.seedReadyWords(5)
		require.NoError(t, s.store.SetStudyNewWordsPerDay(s.ctx, s.owner.ID, "de", 0, s.clock.Now()))
		studyDay := domain.StudyDay(s.clock.Now())
		page := s.page()
		assert.NotContains(t, page, "study-card-heading")
		require.Equal(t, http.StatusSeeOther, s.post("/study/no-new-words-today", url.Values{"language": {"de"}}).Code)
		flagged := s.dayPlan("de", studyDay)
		assert.True(t, flagged.NoNewWordsToday)
		assert.Empty(t, replanNewWordItems(flagged))
		require.Equal(t, http.StatusSeeOther, s.post("/study/no-new-words-today/undo", url.Values{"language": {"de"}}).Code)
		assert.False(t, s.dayPlan("de", studyDay).NoNewWordsToday)
	})
	t.Run("undone after 05:00 leaves the old plan as it stands", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.seedReadyWords(10)
		s.page()
		oldDay := domain.StudyDay(s.clock.Now())
		require.Equal(t, http.StatusSeeOther, s.post("/study/no-new-words-today", url.Values{"language": {"de"}}).Code)
		oldPlan := s.dayPlan("de", oldDay)
		require.True(t, oldPlan.NoNewWordsToday)

		s.clock.Set(time.Date(2026, 11, 26, 4, 5, 0, 0, time.UTC)) // 05:05 Europe/Berlin
		require.Equal(t, http.StatusSeeOther, s.post("/study/no-new-words-today/undo", url.Values{"language": {"de"}}).Code)
		assert.Equal(t, oldPlan, s.dayPlan("de", oldDay), "the old plan is untouched")
		newDay := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		assert.False(t, newDay.NoNewWordsToday, "the new day's plan has no flag")
	})
}

func TestStudyNewWordsPerDayUnderMaintainingOrPausedLeavesPlanAlone(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			s := newStudyHarness(t)
			s.seedReadyWords(10)
			s.seedReviewedWords(1)
			s.setStatus(status)
			studyDay := domain.StudyDay(s.clock.Now())
			require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
			before := s.dayPlan("de", studyDay)
			require.Empty(t, replanNewWordItems(before))
			require.Equal(t, http.StatusSeeOther, s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"30"}}).Code)
			saved, err := s.store.StudyNewWordsPerDay(s.ctx, s.owner.ID, "de")
			require.NoError(t, err)
			assert.Equal(t, domain.StudyNewWordsPerDay(30), saved)
			assert.Equal(t, before, s.dayPlan("de", studyDay), "the setting is saved without changing the plan")
		})
	}
}

func TestStudyForecastLineCountsDueProductionReviews(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus", "buch"}, map[string]float64{"haus": 4.2, "buch": 4.2})
	words := s.seedProductionWords("haus", "buch")
	s.seedMatureWord("de", "woche")
	now := s.clock.Now()
	tomorrowStart := domain.NextStudyDayStart(now)
	s.exec(`UPDATE study_progress SET due=$2, last_review=$3, scheduled_days=30 WHERE owner_id=$1 AND canonical_lemma='woche'`,
		s.owner.ID, tomorrowStart.Add(time.Hour), now.Add(-48*time.Hour))
	// buch has no Production progress, so it is only a first attempt and not
	// forecast; haus has a due Production review tomorrow.
	s.seedDueProductionReview(words["haus"], tomorrowStart.Add(time.Hour))

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, page, "About 2 reviews tomorrow", "one recognition review and one Production review")
	assert.Contains(t, page, `id="study-forecast"`)
	assert.Contains(t, page, `action="/study/no-new-words-today"`)
	assert.Contains(t, page, "No new words today")

	// Pausing removes Production reviews from the forecast line.
	s.setStatus(domain.StudyStatusPaused)
	paused := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, paused, "About 1 review tomorrow", "a Paused language forecasts recognition reviews only")
}

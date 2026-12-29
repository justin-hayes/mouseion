//go:build integration

package webapp

import (
	"fmt"
	"net/http"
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

func TestStudyNewWordsPerDayLoweringShortensTodayAndRaisingStartsTomorrow(t *testing.T) {
	t.Parallel()
	s := newReplanHarness(t)
	studyDay := domain.StudyDay(s.clock.Now())
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	beforeLower := s.dayPlan("de", studyDay)
	require.Equal(t, 10, planNonRemovedNewWordCount(beforeLower))

	// Lower New words a day to 5: unshown entries leave from the end with
	// reason setting, and the unshown part is re-spread.
	var unshown []domain.StudyDayPlanItem
	for _, item := range replanActiveNewWordItems(beforeLower) {
		if item.ShownAt.IsZero() {
			unshown = append(unshown, item)
		}
	}
	sort.Slice(unshown, func(i, j int) bool { return unshown[i].Position > unshown[j].Position })
	require.Len(t, unshown, 10)
	expectedRemoved := map[string]bool{}
	for _, item := range unshown[:5] {
		expectedRemoved[item.ID] = true
	}
	response := s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"5"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=new-words-per-day", response.Header().Get("Location"))
	details := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	assert.Contains(t, details, "German: New words a day is now 5.")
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
	assert.Equal(t, 5, removed)

	// Raising New words a day to 10 again changes nothing today and gets
	// nothing back that lowering removed; the details page says the extra
	// words start with the next Study day.
	beforeRaise := lowered
	response = s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"10"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=new-words-per-day-next-day", response.Header().Get("Location"))
	details = getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	assert.Contains(t, details, "German: New words a day is now 10. The extra words start with your next Study day.")
	raised := s.dayPlan("de", studyDay)
	assert.Equal(t, 5, planNonRemovedNewWordCount(raised), "raising restores nothing lowered that day")
	assert.Equal(t, beforeRaise.Items, raised.Items, "raising changes nothing in a plan that holds an entry")
	assert.Equal(t, beforeRaise.Remaining(), raised.Remaining(), "today's remaining count does not grow on raise")
	assert.Contains(t, s.page(), fmt.Sprintf("%d reviews left today.", raised.Remaining()))

	// The next Study day's plan takes the raised setting.
	s.clock.Set(s.clock.Now().Add(24 * time.Hour))
	s.clearTodayPlan()
	next, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Equal(t, 10, planNonRemovedNewWordCount(next), "the raised number applies to the next day's plan")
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

	// Raising to 20 adds nothing to a plan that holds an entry, and never
	// replaces the Discarded slot.
	require.Equal(t, http.StatusSeeOther, s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"20"}}).Code)
	raised := s.dayPlan("de", studyDay)
	assert.Equal(t, same.Items, raised.Items, "raising changes nothing in a plan that holds an entry")
	assert.Len(t, replanNewWordItems(raised), 10)
	identities := map[domain.StudyItem]bool{}
	for _, item := range replanNewWordItems(raised) {
		assert.False(t, identities[item.Item], "raising creates no duplicate identity")
		identities[item.Item] = true
		if item.Item.CanonicalLemma == card.CanonicalLemma {
			assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, item.RemovedReason)
		}
	}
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

// TestStudyForecastLineCountsDueProductionReviews proves tomorrow's forecast
// counts an eligible Marked known word's due Production review while a mark
// removes its recognition review count (ADR 0207 §2).
func TestStudyForecastLineCountsDueProductionReviews(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus", "buch"}, map[string]float64{"haus": 4.2, "buch": 4.2})
	words := s.seedProductionWords("haus", "buch")
	now := s.clock.Now()
	tomorrowStart := domain.NextStudyDayStart(now)
	// haus's recognition review and Production review are both due tomorrow.
	// buch has no Production progress, so it is only a first attempt and is
	// not forecast.
	s.exec(`UPDATE study_progress SET due=$2, last_review=$3, scheduled_days=30 WHERE owner_id=$1 AND canonical_lemma='haus'`,
		s.owner.ID, tomorrowStart.Add(time.Hour), now.Add(-48*time.Hour))
	s.seedDueProductionReview(words["haus"], tomorrowStart.Add(time.Hour))

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, page, "About 2 reviews tomorrow", "haus's recognition review and due Production review are both counted")
	assert.Contains(t, page, `id="study-forecast"`)

	// Pausing removes Production reviews from the forecast line.
	s.setStatus(domain.StudyStatusPaused)
	paused := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, paused, "About 1 review tomorrow", "a Paused language forecasts recognition reviews only")

	// Marking haus known removes its recognition review from the forecast
	// while its due Production review stays counted.
	s.setStatus(domain.StudyStatusMaintaining)
	_, err := s.store.MarkStudyWordsKnown(s.ctx, s.owner.ID, "de", []domain.StudyItem{words["haus"].StudyItem}, domain.StudyKnownMarkRow, now.Add(time.Minute))
	require.NoError(t, err)
	marked := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, marked, "About 1 review tomorrow", "the mark removes haus's recognition count but keeps its due Production review count")
	forecast, err := s.store.StudyReviewForecast(s.ctx, s.owner.ID, "de", now.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, 1, forecast, "the marked word's due Production review remains forecast")
}

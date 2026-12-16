package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyForecastTextHandlesZeroOneAndMany(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "About 0 reviews tomorrow", studyForecastText(0))
	assert.Equal(t, "About 1 review tomorrow", studyForecastText(1))
	assert.Equal(t, "About 2 reviews tomorrow", studyForecastText(2))
}

// The fixture session's header controls set and undo No new words today over
// plain form posts, re-planning the fixture store's plan, and refuse forged or
// foreign posts without recording anything.
func TestStudyNoNewWordsTodayOverTheFixtureStore(t *testing.T) {
	t.Parallel()
	table := domain.StudyFrequencyTable{"fixture-waiting-0": 4.2, "fixture-waiting-1": 4.2}
	h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
		fixtureStore, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		fixtureStore.WithStudyFrequencies(func(string) domain.StudyFrequencyTable { return table })
	})
	seedReadyBatch(t, store)
	require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
	planBefore, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	require.NoError(t, err)
	require.Len(t, planBefore.Items, 2, "two planned new words")
	shownCount := 0
	for _, item := range planBefore.Items {
		if !item.ShownAt.IsZero() {
			shownCount++
		}
	}
	require.Equal(t, 1, shownCount, "the served card is shown")

	response := readingTestRequest(t, h, "/study/no-new-words-today", url.Values{
		"csrf_token": {csrf}, "language": {"de"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study?no-new-words-today=1", response.Header().Get("Location"))
	flagged, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	require.NoError(t, err)
	assert.True(t, flagged.NoNewWordsToday)
	removed := 0
	for _, item := range flagged.Items {
		if item.RemovedAt.IsZero() {
			continue
		}
		removed++
		assert.Equal(t, domain.StudyDayPlanRemovedSetting, item.RemovedReason)
		assert.True(t, item.ShownAt.IsZero(), "only unshown new words leave")
	}
	assert.Equal(t, 1, removed)
	assert.Equal(t, 1, flagged.Remaining(), "the shown card still counts")
	page := getAs(t, h, "/de/study", cookies).Body.String()
	assert.Contains(t, page, `action="/study/no-new-words-today/undo"`)
	assert.Contains(t, page, "Undo No new words today")
	assert.Contains(t, page, `id="study-forecast"`)

	// A forged token, a signed-out request and a foreign language record
	// nothing.
	assert.Equal(t, http.StatusForbidden, readingTestRequest(t, h, "/study/no-new-words-today/undo", url.Values{
		"csrf_token": {"forged"}, "language": {"de"},
	}, cookies).Code)
	assert.NotEqual(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/no-new-words-today/undo", url.Values{
		"csrf_token": {csrf}, "language": {"de"},
	}, nil).Code)
	assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/study/no-new-words-today/undo", url.Values{
		"csrf_token": {csrf}, "language": {"la"},
	}, cookies).Code)
	still, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	require.NoError(t, err)
	assert.Equal(t, flagged, still, "refused requests record nothing")

	undo := readingTestRequest(t, h, "/study/no-new-words-today/undo", url.Values{
		"csrf_token": {csrf}, "language": {"de"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	restored, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	require.NoError(t, err)
	assert.False(t, restored.NoNewWordsToday)
	assert.Empty(t, planItemRemoved(restored), "undo restores every setting tombstone")
	assert.Equal(t, planBefore.Items, restored.Items, "undo restores the same entries and positions")
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), `action="/study/no-new-words-today"`)
}

func planItemRemoved(plan domain.StudyDayPlan) []string {
	var removed []string
	for _, item := range plan.Items {
		if !item.RemovedAt.IsZero() {
			removed = append(removed, item.ID)
		}
	}
	return removed
}

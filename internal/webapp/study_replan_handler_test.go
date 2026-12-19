package webapp

import (
	"net/http"
	"net/url"
	"testing"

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

// Saving New words a day re-plans Today through the handler and the rendered
// page keeps tomorrow's forecast line.
func TestStudyNewWordsPerDayReplanPageShowsTheForecast(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	now := clock.Now()
	require.NoError(t, store.SetStudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de", 0, now))
	seedForecastDueReview(t, store, "wiese", now)
	seedForecastDueReview(t, store, "wolke", now)
	before := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, before.Code)
	require.Contains(t, before.Body.String(), `id="study-forecast"`)
	require.Contains(t, before.Body.String(), "About 2 reviews tomorrow")

	response := readingTestRequest(t, h, "/study/new-words-per-day", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "new_words_per_day": {"20"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	after := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, after.Code)
	require.Contains(t, after.Body.String(), `id="study-forecast"`)
	require.Contains(t, after.Body.String(), "About 2 reviews tomorrow")
}

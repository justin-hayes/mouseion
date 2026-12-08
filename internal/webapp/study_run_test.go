package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyRunQueryAndPaths(t *testing.T) {
	t.Parallel()
	none := studyRun{}
	skipping := studyRun{On: true}.Skipping("it").Skipping("el")
	assert.Empty(t, none.Query(), "outside a run there is no query")
	assert.Equal(t, "run=1&skip=it&skip=el", skipping.Query())
	assert.Equal(t, "/study/run/continue?from=de&skip=it&skip=el", skipping.ContinueFrom("de"))
	assert.Equal(t, "/study/run/done?skip=it&skip=el", skipping.donePath())
	assert.Equal(t, "/study/run/done", studyRun{On: true}.donePath())
	assert.Equal(t, "/it/study?run=1&skip=it&skip=el", skipping.todayPath("it"))
}

func TestStudyRunSkippingDoesNotChangeTheRunItIsCalledOn(t *testing.T) {
	t.Parallel()
	base := studyRun{On: true, Skips: make([]string, 1, 4)}
	base.Skips[0] = "it"
	_ = base.Skipping("el")
	assert.Equal(t, []string{"it"}, base.Skips)
}

func TestStudyRunOfReadsOnlyARun(t *testing.T) {
	t.Parallel()
	shell := &shellView{Options: []activeStudyLanguageOption{{Language: "de"}, {Language: "it"}, {Language: "la"}}}
	for _, run := range []string{"", "2", "true"} {
		t.Run("run="+run, func(t *testing.T) {
			got := studyRunOf(url.Values{"run": {run}, "skip": {"it"}}, shell, "de")
			require.False(t, got.On)
			require.Empty(t, got.Skips)
		})
	}
	t.Run("skips are cleaned", func(t *testing.T) {
		got := studyRunOf(url.Values{"run": {"1"}, "skip": {"it", "IT", "zz", "fr", "de", ""}}, shell, "de")
		require.Equal(t, studyRun{On: true, Skips: []string{"it"}}, got)
	})
}

func TestStudyRunSkippedOfFallsBackToTheCode(t *testing.T) {
	t.Parallel()
	shell := &shellView{Options: []activeStudyLanguageOption{{Language: "it", HasBooks: true}}}
	assert.Equal(t, []studyRunSkipped{{Language: "it", Label: "Italian"}, {Language: "zz", Label: "zz"}}, studyRunSkippedOf(shell, []string{"it", "zz"}))
	assert.Equal(t, []studyRunSkipped{{Language: "it", Label: "it"}}, studyRunSkippedOf(nil, []string{"it"}))
	assert.Empty(t, studyRunSkippedOf(shell, nil))
}

func TestStudyRunIsDegradedWhenTheDueCountCannotBeRead(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Study = dueCountFailure{StudyStore: services.Store.Study}
	})
	t.Run("the overview keeps its rows and shows no unavailable note", func(t *testing.T) {
		page := getAs(t, h, "/study", cookies).Body.String()
		require.Contains(t, page, `id="study-overview"`, "the rows stay")
		require.Contains(t, page, `href="/de/study"`, "a row still links to its Today")
		require.NotContains(t, page, `id="study-run-unavailable"`)
		require.NotContains(t, page, `id="study-run-start"`)
	})
	t.Run("Start all goes back to the overview", func(t *testing.T) {
		response := readingTestRequest(t, h, studyRunStartPath, url.Values{"csrf_token": {csrf}}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		require.Equal(t, "/study", response.Header().Get("Location"))
	})
	t.Run("Continue goes back to the handoff", func(t *testing.T) {
		response := getAs(t, h, "/study/run/continue?from=de&skip=it", cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		require.Equal(t, "/de/study?run=1&skip=it", response.Header().Get("Location"))
	})
}

func TestStudyRunStartRefusesAForgedCSRFToken(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	response := readingTestRequest(t, h, studyRunStartPath, url.Values{"csrf_token": {"forged"}}, cookies)
	require.Equal(t, http.StatusForbidden, response.Code)
	require.Empty(t, response.Header().Get("Location"), "a refused request does not redirect")
}

func TestStudyRunStartGoesToTheOverviewWithWorkLeft(t *testing.T) {
	t.Parallel()
	now := time.Now()
	h, cookies, csrf, store := readingFixtureSessionWith(t, func(services *Services) {
		services.Clock = func() time.Time { return now }
	})
	store.SeedDueStudyReviews(fixtures.OwnerID, 2, now)

	response := readingTestRequest(t, h, studyRunStartPath, url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	require.Equal(t, "/study", response.Header().Get("Location"), "it reads no run state, even when a language has work left")
}

func TestStudyRunHandoffExplainsADegradedCount(t *testing.T) {
	t.Parallel()
	view := studyPageView{Available: true, Language: "de", Run: studyRun{On: true}, RunDegraded: true, RunLabel: "German"}
	page := renderPattern(t, StudyRunHandoff(view), "")
	assert.Contains(t, page, `id="study-run-degraded"`)
	assert.Contains(t, page, "cannot be chosen")
	assert.Contains(t, page, `id="study-run-reload" class="button" href="/de/study?run=1"`)
	assert.NotContains(t, page, "study-run-continue")
}

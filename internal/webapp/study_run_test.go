package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Study run is retired: its old addresses still work as redirects, and a
// Today that still carries run or skip parameters shows the ordinary Today.

func TestRetiredStudyRunAddressesRedirectToTheOverview(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)

	for _, path := range []string{
		"/study/run/continue",
		"/study/run/continue?from=de",
		"/study/run/continue?from=de&skip=it",
		"/study/run/done",
		"/study/run/done?skip=it&skip=el",
	} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			response := getAs(t, h, path, cookies)
			assert.Equal(t, http.StatusMovedPermanently, response.Code, path)
			assert.Equal(t, "/study", response.Header().Get("Location"), path)
		})
	}
}

func TestRetiredStartAllRedirectsToTheOverview(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := readingFixtureSession(t)

	t.Run("an old overview form goes to the overview", func(t *testing.T) {
		t.Parallel()
		response := readingTestRequest(t, h, "/study/run", url.Values{"csrf_token": {csrf}}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/study", response.Header().Get("Location"))
	})

	t.Run("a forged CSRF token is refused", func(t *testing.T) {
		t.Parallel()
		response := readingTestRequest(t, h, "/study/run", url.Values{"csrf_token": {"forged"}}, cookies)
		require.Equal(t, http.StatusForbidden, response.Code)
		assert.Empty(t, response.Header().Get("Location"), "a refused request does not redirect")
	})
}

func TestTodayIgnoresStaleRunParameters(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)

	response := getAs(t, h, "/de/study?run=1&skip=it", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()

	t.Run("a done Today shows the ordinary finished state", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `id="study-finished"`)
	})
	t.Run("the run's card, handoff and fields are absent", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, `id="study-run"`)
		require.NotContains(t, page, `name="run"`)
		require.NotContains(t, page, "study-run-handoff")
		require.NotContains(t, page, `name="skip"`)
	})
}

func TestTodayPostsDropStaleRunParameters(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := readingFixtureSession(t)

	t.Run("the redirect returns to the plain Today", func(t *testing.T) {
		t.Parallel()
		response := readingTestRequest(t, h, "/study/batches/decline", url.Values{
			"csrf_token": {csrf},
			"language":   {"de"},
			"run":        {"1"},
			"skip":       {"it"},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
	})

	t.Run("a forged CSRF token is refused", func(t *testing.T) {
		t.Parallel()
		response := readingTestRequest(t, h, "/study/batches/decline", url.Values{
			"csrf_token": {"forged"},
			"language":   {"de"},
			"run":        {"1"},
		}, cookies)
		require.Equal(t, http.StatusForbidden, response.Code)
		assert.Empty(t, response.Header().Get("Location"), "a refused request does not redirect")
	})
}

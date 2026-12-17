package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Study run routes are retired and answer the ordinary not-found
// response, and a Today that still carries run or skip parameters shows the
// ordinary Today.

func TestRetiredStudyRunAddressesAreNotFound(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := readingFixtureSession(t)
	ordinary := getAs(t, h, "/no-such-study-run-page", cookies)
	require.Equal(t, http.StatusNotFound, ordinary.Code)

	t.Run("POST /study/run", func(t *testing.T) {
		t.Parallel()
		response := readingTestRequest(t, h, "/study/run", url.Values{"csrf_token": {csrf}}, cookies)
		assert.Equal(t, ordinary.Code, response.Code)
		assert.Equal(t, ordinary.Body.String(), response.Body.String())
		assert.Empty(t, response.Header().Get("Location"))
	})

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
			assert.Equal(t, ordinary.Code, response.Code, path)
			assert.Equal(t, ordinary.Body.String(), response.Body.String(), path)
			assert.Empty(t, response.Header().Get("Location"), path)
		})
	}
}

func TestTodayIgnoresStaleRunParameters(t *testing.T) {
	t.Parallel()
	h, cookies, _, _, _ := studyFixtureSession(t)

	response := getAs(t, h, "/de/study?run=1&skip=it", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()

	t.Run("Today still serves its card", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, "Show answer")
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

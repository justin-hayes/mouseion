package webapp

import (
	"net/http"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Study tab opens the overview and is current on every Study page, and the
// language picker leads to the chosen language's Today.
func TestStudyTabOpensTheOverviewAndIsCurrentOnStudyPages(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)

	books := getAs(t, h, "/reading", cookies)
	require.Equal(t, http.StatusOK, books.Code)
	assert.Contains(t, books.Body.String(), `href="/study"`, "the Study tab opens the overview")
	assert.NotContains(t, books.Body.String(), `href="/study" aria-current="page"`)

	for _, path := range []string{"/study", "/de/study", "/de/study/reports"} {
		t.Run(path, func(t *testing.T) {
			response := getAs(t, h, path, cookies)
			require.Equal(t, http.StatusOK, response.Code)
			body := response.Body.String()
			assert.Contains(t, body, `data-navigation-context="study"`)
			assert.Contains(t, body, `href="/study" aria-current="page"`)
			assert.NotContains(t, body, `href="/reading" aria-current="page"`, "Reading is not current on Study pages")
		})
	}

	picker := getAs(t, h, "/study-language?to=study&lang=it", cookies)
	require.Equal(t, http.StatusSeeOther, picker.Code)
	assert.Equal(t, "/it/study", picker.Header().Get("Location"))
}

// The Study tab is current on the remediation page a Wrong-word report opens.
func TestStudyTabIsCurrentOnTheRemediationPage(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyHandlerSession(t, nil)
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")
	takeStudyHandlerBatch(t, h, cookies, csrf)
	progress := progressOf(t, store)
	require.NotEmpty(t, progress)

	report, err := store.CreateStudyReport(t.Context(), fixtures.OwnerID, domain.StudyReportRecord{
		ProgressID: progress[0].ID, MaterialID: progress[0].MaterialID, Kind: domain.StudyReportWrongWord, CreatedAt: clock.Now(),
	})
	require.NoError(t, err)

	response := getAs(t, h, "/study/reports/"+report.ID+"/remediation", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `data-navigation-context="study"`)
	assert.Contains(t, body, `href="/study" aria-current="page"`)
}

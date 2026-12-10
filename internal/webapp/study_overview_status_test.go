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

// A status choice is saved and rendered on the overview, and changes no Study
// progress or material.
func TestStudyOverviewStatusChoicePersistsAndChangesNothingElse(t *testing.T) {
	t.Parallel()
	h, cookies, token, store := fixtureSessionWithStore(t, fixtures.NewStore(), nil)
	ctx := t.Context()
	progressBefore, err := store.ListStudyProgress(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	countsBefore, err := store.CountStudyMaterial(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, getAs(t, h, "/study", cookies).Code, "the overview shows the default")
	statuses, err := store.StudyLanguageStatuses(ctx, fixtures.OwnerID)
	require.NoError(t, err)
	require.Empty(t, statuses, "showing the default Acquiring writes nothing")

	response := performReadingRequest(t, h, http.MethodPost, "/study/status", url.Values{
		"csrf_token": {token}, "language": {"de"}, "status": {"paused"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	require.Equal(t, "/study?status=paused&status_language=de", response.Header().Get("Location"))

	statuses, err = store.StudyLanguageStatuses(ctx, fixtures.OwnerID)
	require.NoError(t, err)
	require.Equal(t, domain.StudyStatusPaused, statuses["de"])
	page := getAs(t, h, response.Header().Get("Location"), cookies).Body.String()
	assert.Contains(t, page, "German is now Paused.")
	assert.Contains(t, page, `aria-label="German Study status: Paused"`)
	_, rows := overviewRowsFromPage(t, page)
	assert.Contains(t, rows["de"], `aria-label="German Study status: Paused"`)

	progressAfter, err := store.ListStudyProgress(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, progressBefore, progressAfter, "Study progress is unchanged")
	countsAfter, err := store.CountStudyMaterial(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, countsBefore, countsAfter, "Study material is unchanged")

	require.Equal(t, http.StatusSeeOther, performReadingRequest(t, h, http.MethodPost, "/study/status", url.Values{
		"csrf_token": {token}, "language": {"de"}, "status": {"maintaining"},
	}, cookies).Code)
	statuses, err = store.StudyLanguageStatuses(ctx, fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusMaintaining, statuses["de"], "choosing again replaces the status")
}

// A forged request, a language outside the learner's list, a language Study
// does not serve and an unknown status are refused and record nothing.
func TestStudyOverviewStatusRefusesRequestsItCannotCarryOut(t *testing.T) {
	t.Parallel()
	h, cookies, token, store := fixtureSessionWithStore(t, fixtures.NewStore(), nil)
	status := func(t *testing.T, form url.Values) int {
		t.Helper()
		form.Set("csrf_token", token)
		return performReadingRequest(t, h, http.MethodPost, "/study/status", form, cookies).Code
	}

	forged := url.Values{"language": {"de"}, "status": {"paused"}}
	assert.Equal(t, http.StatusForbidden, performReadingRequest(t, h, http.MethodPost, "/study/status", forged, cookies).Code, "a missing CSRF token is refused")
	assert.Equal(t, http.StatusNotFound, status(t, url.Values{"language": {"xx"}, "status": {"paused"}}), "a language Study does not serve is refused")
	assert.Equal(t, http.StatusNotFound, status(t, url.Values{"language": {"el"}, "status": {"paused"}}), "a language that is not one of the learner's is refused")
	assert.Equal(t, http.StatusBadRequest, status(t, url.Values{"language": {"de"}, "status": {"asleep"}}), "an unknown status is refused")

	statuses, err := store.StudyLanguageStatuses(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Empty(t, statuses, "a refusal records nothing")
}

// The status notice names the status the row now shows, not the one the query
// claims, and only for a listed language Study serves.
func TestStudyOverviewStatusNoticeFollowsTheListedRows(t *testing.T) {
	t.Parallel()
	rows := []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusPaused},
		{Language: "xx", Label: "Klingon", Available: false, Status: domain.StudyStatusAcquiring},
	}
	tests := []struct {
		name  string
		query url.Values
		want  string
	}{
		{name: "the saved status is named", query: url.Values{"status_language": {"de"}, "status": {"paused"}}, want: "German is now Paused."},
		{name: "the query cannot claim another status", query: url.Values{"status_language": {"de"}, "status": {"acquiring"}}, want: "German is now Paused."},
		{name: "an unserved language gets none", query: url.Values{"status_language": {"xx"}, "status": {"paused"}}},
		{name: "a language that is not listed gets none", query: url.Values{"status_language": {"zz"}, "status": {"paused"}}},
		{name: "an unknown status gets none", query: url.Values{"status_language": {"de"}, "status": {"asleep"}}},
		{name: "no query gets none", query: url.Values{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, studyStatusNotice(tt.query, rows))
		})
	}
}

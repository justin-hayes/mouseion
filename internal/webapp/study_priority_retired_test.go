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

// The retired Study priority form checks CSRF, records nothing and sends the
// learner back to the overview (ADR 0195 §4-§5).
func TestRetiredStudyPriorityRedirectsToTheOverview(t *testing.T) {
	t.Parallel()
	h, cookies, token, store := fixtureSessionWithStore(t, fixtures.NewStore(), nil)
	before, err := store.StudyLanguageStatuses(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	beforeLogs, err := store.ListStudyReviewLog(t.Context(), fixtures.OwnerID, "missing")
	require.NoError(t, err)

	response := performReadingRequest(t, h, http.MethodPost, "/study/priority",
		url.Values{"csrf_token": {token}, "language": {"it"}, "direction": {"up"}}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/study", response.Header().Get("Location"))

	after, err := store.StudyLanguageStatuses(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, before, after, "the retired form records no Study status")
	afterLogs, err := store.ListStudyReviewLog(t.Context(), fixtures.OwnerID, "missing")
	require.NoError(t, err)
	assert.Equal(t, beforeLogs, afterLogs)

	forged := performReadingRequest(t, h, http.MethodPost, "/study/priority",
		url.Values{"csrf_token": {"forged"}, "language": {"it"}, "direction": {"up"}}, cookies)
	assert.Equal(t, http.StatusForbidden, forged.Code, "a forged CSRF token is refused")
}

// The overview renders no priority controls or notices, and its Paused group is
// collapsed unless the learner opens it.
func TestStudyOverviewHasNoPriorityControlsOrNotice(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "fr", Label: "French", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyOverviewActive},
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyOverviewActive},
		{Language: "el", Label: "Greek", Available: true, Status: domain.StudyStatusPaused, Group: domain.StudyOverviewPaused},
		{Language: "xx", Label: "Xx", Group: domain.StudyOverviewUnserved},
	})
	require.NotContains(t, page, `action="/study/priority"`)
	require.NotContains(t, page, "Move up")
	require.NotContains(t, page, "Move down")
	require.NotContains(t, page, `aria-label="Move `)
	require.NotContains(t, page, `id="study-priority-notice"`)
	require.NotContains(t, page, `id="study-priority-refused"`)
	require.NotContains(t, page, "is now number")
	require.NotContains(t, page, "<details open")
}

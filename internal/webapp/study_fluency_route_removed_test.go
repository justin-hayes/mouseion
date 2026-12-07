package webapp

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Recording a Fluency response is gone (spec #3295): the route is an ordinary
// not-found and a request records no Study progress.
func TestStudyFluencyResponseRouteIsNotFound(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	ctx := context.Background()
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "de", 1, time.Now())
	before, err := store.ListStudyProgress(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.NotEmpty(t, before, "there is Study progress to leave unchanged")

	form := url.Values{"csrf_token": {csrf}, "language": {"de"}, "context": {"context-1"}, "response": {"recognised"}}
	response := readingTestRequest(t, h, "/study/fluency/responses", form, cookies)
	assert.Equal(t, http.StatusNotFound, response.Code)

	after, err := store.ListStudyProgress(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, before, after, "a removed route records no Study progress")
}

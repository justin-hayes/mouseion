package webapp

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Removing a Boost from Today is gone: the action is an unknown route, and a
// request changes no Study progress.
func TestStudyBoostRemoveRouteIsNotFound(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	ctx := context.Background()
	before, err := store.ListStudyProgress(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)

	form := url.Values{"csrf_token": {csrf}, "language": {"de"}}
	response := readingTestRequest(t, h, "/study/boosts/retired-boost/remove", form, cookies)
	assert.Equal(t, http.StatusNotFound, response.Code)

	after, err := store.ListStudyProgress(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, before, after, "a removed route records no Study progress")
}

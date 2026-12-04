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

// Boosting a Book is gone (spec #3274): the route is an ordinary not-found and
// a request records nothing.
func TestBookBoostRouteIsNotFound(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	ctx := context.Background()
	before, err := store.GetBookDetail(ctx, fixtures.OwnerID, fixtures.BookID)
	require.NoError(t, err)

	response := readingTestRequest(t, h, bookDetailURL(fixtures.BookID)+"/boost", url.Values{"csrf_token": {csrf}}, cookies)
	assert.Equal(t, http.StatusNotFound, response.Code)

	after, err := store.GetBookDetail(ctx, fixtures.OwnerID, fixtures.BookID)
	require.NoError(t, err)
	assert.Equal(t, before, after, "a removed Boost records nothing")
}

// Removing a Boost from Today is gone: the action is an unknown route, and a
// request changes no Study progress.
func TestStudyBoostRemoveRouteIsNotFound(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	ctx := context.Background()
	before, err := store.ListStudyProgress(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)

	form := url.Values{"csrf_token": {csrf}, "language": {"de"}}
	response := readingTestRequest(t, h, "/study/boosts/"+fixtures.BookID+"/remove", form, cookies)
	assert.Equal(t, http.StatusNotFound, response.Code)

	after, err := store.ListStudyProgress(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, before, after, "a removed route records no Study progress")
}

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

// Boosting a Book is gone (spec #3274): the route is an ordinary not-found and
// a request records nothing.
func TestBookBoostRouteIsNotFound(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	ctx := context.Background()
	before, err := store.GetBookDetail(ctx, fixtures.OwnerID, fixtures.BookID)
	require.NoError(t, err)
	beforeBoosts, err := store.ListStudyBoostsForBook(ctx, fixtures.OwnerID, fixtures.BookID, nil)
	require.NoError(t, err)

	response := readingTestRequest(t, h, bookDetailURL(fixtures.BookID)+"/boost", url.Values{"csrf_token": {csrf}}, cookies)
	assert.Equal(t, http.StatusNotFound, response.Code)

	after, err := store.GetBookDetail(ctx, fixtures.OwnerID, fixtures.BookID)
	require.NoError(t, err)
	assert.Equal(t, before, after, "a removed Boost records nothing")
	afterBoosts, err := store.ListStudyBoostsForBook(ctx, fixtures.OwnerID, fixtures.BookID, nil)
	require.NoError(t, err)
	assert.Equal(t, beforeBoosts, afterBoosts, "and starts no Boost")
}

// Removing a Boost from Today is gone: the action is an unknown route, and a
// request ends no Boost and changes no Study progress.
func TestStudyBoostRemoveRouteIsNotFound(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	ctx := context.Background()
	before, err := store.ListStudyProgress(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	boost, err := store.StartStudyBoost(ctx, fixtures.OwnerID, fixtures.BookID, "", time.Now())
	require.NoError(t, err)

	form := url.Values{"csrf_token": {csrf}, "language": {"de"}}
	response := readingTestRequest(t, h, "/study/boosts/"+boost.ID+"/remove", form, cookies)
	assert.Equal(t, http.StatusNotFound, response.Code)

	after, err := store.ListStudyProgress(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, before, after, "a removed route records no Study progress")
	boosts, err := store.ListStudyBoostsForBook(ctx, fixtures.OwnerID, fixtures.BookID, nil)
	require.NoError(t, err)
	require.Len(t, boosts, 1, "a removed route ends no Boost")
	assert.Equal(t, boost.ID, boosts[0].ID)
}

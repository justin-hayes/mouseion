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

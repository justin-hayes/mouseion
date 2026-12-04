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

// Read next is gone (ADR 0153 §3): starting and switching the Current reading
// are unknown routes, and a request records nothing.
func TestReadNextRoutesAreNotFound(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	ctx := context.Background()
	before, err := store.GetCurrentReadingAcrossLanguages(ctx, fixtures.OwnerID)
	require.NoError(t, err)
	beforeDetail, err := store.GetBookDetail(ctx, fixtures.OwnerID, fixtures.BookID)
	require.NoError(t, err)

	form := url.Values{"csrf_token": {csrf}}
	for _, path := range []string{
		"/reading/books/" + fixtures.BookID + "/start",
		"/reading/books/" + fixtures.BookID + "/switch",
	} {
		t.Run("POST "+path, func(t *testing.T) {
			assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, path, form, cookies).Code)
		})
	}

	after, err := store.GetCurrentReadingAcrossLanguages(ctx, fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, before, after, "a removed Read next records no Current reading")
	afterDetail, err := store.GetBookDetail(ctx, fixtures.OwnerID, fixtures.BookID)
	require.NoError(t, err)
	assert.Equal(t, beforeDetail.WorkflowBucket(), afterDetail.WorkflowBucket())
	assert.Equal(t, beforeDetail.CompletionCount, afterDetail.CompletionCount)
}

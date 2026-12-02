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

// Read again and Move to To Read are gone (ADR 0153): returning a Book to To
// Read by hand is an unknown route, and a request records nothing.
func TestReadAgainAndMoveToReadRoutesAreNotFound(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	ctx := context.Background()
	before, err := store.GetBookDetail(ctx, fixtures.OwnerID, fixtures.BookID)
	require.NoError(t, err)

	form := url.Values{"csrf_token": {csrf}}
	for _, path := range []string{
		"/library/books/" + fixtures.BookID + "/to-read",
		"/library/books/" + fixtures.BookID + "/read-again",
	} {
		t.Run("POST "+path, func(t *testing.T) {
			assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, path, form, cookies).Code)
		})
	}

	after, err := store.GetBookDetail(ctx, fixtures.OwnerID, fixtures.BookID)
	require.NoError(t, err)
	assert.Equal(t, before.WorkflowBucket(), after.WorkflowBucket(), "a removed route records no disposition")
	assert.Equal(t, before.CompletionCount, after.CompletionCount, "a removed route records no completion")
}

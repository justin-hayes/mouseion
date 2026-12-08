package webapp

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/require"
)

// Remove from Reading is gone (ADR 0167 §2): posting to its former route is an
// unknown route, and a request records nothing.
func TestMyBooksRemoveRouteIsNotFound(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	ctx := context.Background()
	beforeBook, err := store.GetBookDetail(ctx, fixtures.OwnerID, fixtures.BookID)
	require.NoError(t, err)
	beforeCurrent, err := store.GetCurrentReadingAcrossLanguages(ctx, fixtures.OwnerID)
	require.NoError(t, err)

	form := url.Values{"csrf_token": {csrf}, "return_to": {"/reading"}}
	response := readingTestRequest(t, h, "/library/books/"+fixtures.BookID+"/remove", form, cookies)

	t.Run("the retired route is an unknown route", func(t *testing.T) {
		require.Equal(t, http.StatusNotFound, response.Code)
	})
	afterBook, err := store.GetBookDetail(ctx, fixtures.OwnerID, fixtures.BookID)
	require.NoError(t, err)
	t.Run("the retired route leaves the bucketing unchanged", func(t *testing.T) {
		require.Equal(t, beforeBook.WorkflowBucket(), afterBook.WorkflowBucket())
	})
	t.Run("the retired route records no completion", func(t *testing.T) {
		require.Equal(t, beforeBook.CompletionCount, afterBook.CompletionCount)
	})
	afterCurrent, err := store.GetCurrentReadingAcrossLanguages(ctx, fixtures.OwnerID)
	require.NoError(t, err)
	t.Run("the retired route leaves the Current reading unchanged", func(t *testing.T) {
		require.Equal(t, beforeCurrent, afterCurrent)
	})
}

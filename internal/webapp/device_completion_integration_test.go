//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// TestDeviceCompletionShowsFinishedOnItsDevice reports a Finished Book status
// through the plugin endpoint and checks the Read tab shows the completion it
// recorded and the Device that reported it.
func TestDeviceCompletionShowsFinishedOnItsDevice(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	s.link(t)

	statusDate := "2026-01-15"
	observed := time.Date(2026, time.January, 15, 18, 0, 0, 0, time.UTC)
	body := fmt.Sprintf(`{"documents":[{"digest":%q,"title":"Resolution book","authors":"Fixture"}],"statuses":[{"digest":%q,"status":"complete","status_date":%q,"observed_at":%d}]}`,
		lookupsDigest, lookupsDigest, statusDate, observed.Unix())
	response := kosyncRequest(t, s.h, http.MethodPost, "/koreader/v1/book-statuses", s.aliceUser, auth.DeviceKey(lookupsPassword), body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())

	page := getAs(t, s.h, "/de/reading?history=read", s.aliceCookies)
	require.Equal(t, http.StatusOK, page.Code)
	html := page.Body.String()
	t.Run("lists the Book on the Read tab with its Device", func(t *testing.T) {
		require.Contains(t, html, `id="`+myBookRowID(s.book.ID)+`"`)
		require.Contains(t, html, "Reading history</strong>: 1 completion")
		require.Contains(t, html, "15 Jan 2026 · Finished on Palma")
	})

	detail, err := s.store.GetBookDetail(t.Context(), s.alice.ID, s.book.ID)
	require.NoError(t, err)
	t.Run("records the Device completion and leaves the Book Read", func(t *testing.T) {
		require.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
		require.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
	})
}

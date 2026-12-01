//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDeviceCompletionShowsFinishedOnItsDevice reports a Finished Book status
// through the plugin endpoint and checks the Read tab shows the completion it
// recorded and the Device that reported it.
func TestDeviceCompletionShowsFinishedOnItsDevice(t *testing.T) {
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
	assert.Contains(t, html, `id="`+myBookRowID(s.book.ID)+`"`)
	assert.Contains(t, html, "Reading history</strong>: 1 completion")
	assert.Contains(t, html, "15 Jan 2026 · Finished on Palma")

	detail, err := s.store.GetBookDetail(t.Context(), s.alice.ID, s.book.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionInbox, detail.Disposition)
	assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
}

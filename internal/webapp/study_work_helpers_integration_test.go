//go:build integration

package webapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// quiesce waits for the planning jobs and preparation a request enqueued to
// finish, then stops the River client so a measured request's own jobs cannot
// run while it is being measured.
func (s *studyHarness) quiesce() {
	s.t.Helper()
	testutil.Eventually(s.t, 60*time.Second, "planning to settle", s.settled)
	require.NoError(s.t, s.client.Stop(s.ctx))
}

// workWithin runs one request and holds the database work it did to budget.
// It is the database-work counterpart of within: on failure it reports the
// call, the work measured, the budget and the heaviest statements. Unlike the
// wall-clock helpers it runs in the ordinary parallel integration suite, which
// is why #3330 and #3331 can reuse it. It returns the measurement and the
// response so a test can compare measurements or assert the measured page.
func (s *studyHarness) workWithin(what string, budget int64, request func() *httptest.ResponseRecorder, want int) (testutil.DatabaseWork, *httptest.ResponseRecorder) {
	s.t.Helper()
	var response *httptest.ResponseRecorder
	work := testutil.MeasureDatabaseWork(s.t, s.ctx, s.store.Pool(), func() { response = request() })
	require.Equal(s.t, want, response.Code, "%s answers %d", what, want)
	s.t.Run(what+" stays within the work budget", func(t *testing.T) {
		work.RequireWithin(t, what, budget)
	})
	return work, response
}

// workPage measures a GET of path. timedPage always visits the Study page; the
// work counterpart takes the path because the measured pages (evidence, Today,
// Reported words) live on other routes.
func (s *studyHarness) workPage(what string, budget int64, path string) (testutil.DatabaseWork, *httptest.ResponseRecorder) {
	s.t.Helper()
	return s.workWithin(what, budget, func() *httptest.ResponseRecorder { return getAs(s.t, s.h, path, s.cookies) }, http.StatusOK)
}

// workPost measures a form post. It mirrors timedPost, which answers with a
// redirect.
func (s *studyHarness) workPost(what string, budget int64, path string, form url.Values) {
	s.t.Helper()
	_, _ = s.workWithin(what, budget, func() *httptest.ResponseRecorder { return s.post(path, form) }, http.StatusSeeOther)
}

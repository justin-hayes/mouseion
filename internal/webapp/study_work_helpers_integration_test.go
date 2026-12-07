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
	requireAnswer(s.t, what, response, want)
	s.requireWorkWithin(what, budget, work)
	return work, response
}

// requireAnswer fails t unless the measured request answered want.
func requireAnswer(t *testing.T, what string, response *httptest.ResponseRecorder, want int) {
	t.Helper()
	require.Equal(t, want, response.Code, "%s answers %d", what, want)
}

// requireWorkWithin holds a measurement to budget in its own subtest.
func (s *studyHarness) requireWorkWithin(what string, budget int64, work testutil.DatabaseWork) {
	s.t.Helper()
	s.t.Run(what+" stays within the work budget", func(t *testing.T) {
		work.RequireWithin(t, what, budget)
	})
}

// workPage measures one GET of the Study page. A visit can enqueue planning or
// reserve material that a repeat would skip, so it is measured once; a page
// that does the same work on every visit uses workRepeatablePage.
func (s *studyHarness) workPage(what string, budget int64) (testutil.DatabaseWork, *httptest.ResponseRecorder) {
	s.t.Helper()
	return s.workWithin(what, budget, func() *httptest.ResponseRecorder { return getAs(s.t, s.h, "/de/study", s.cookies) }, http.StatusOK)
}

// workPost measures a form post. It mirrors timedPost, which answers with a
// redirect.
func (s *studyHarness) workPost(what string, budget int64, path string, form url.Values) {
	s.t.Helper()
	_, _ = s.workWithin(what, budget, func() *httptest.ResponseRecorder { return s.post(path, form) }, http.StatusSeeOther)
}

// workRepeatablePage measures a GET of path up to three times and holds the
// first measurement within budget, or the lightest, to it, so a one-off spike
// on a loaded server does not fail the test (testutil.MeasureDatabaseWorkWithin).
// Use it only for a page that does the same work on every visit; a page whose
// first visit enqueues jobs or reserves material, such as Today, keeps
// workPage. It returns the last response.
func (s *studyHarness) workRepeatablePage(what string, budget int64, path string) *httptest.ResponseRecorder {
	s.t.Helper()
	var response *httptest.ResponseRecorder
	work := testutil.MeasureDatabaseWorkWithin(s.t, s.ctx, s.store.Pool(), budget, nil, func() {
		response = getAs(s.t, s.h, path, s.cookies)
	})
	requireAnswer(s.t, what, response, http.StatusOK)
	s.requireWorkWithin(what, budget, work)
	return response
}

// workRepeatablePost measures a form post up to three times and holds the
// first measurement within budget, or the lightest, to it, so a one-off spike
// on a loaded server does not fail the test (testutil.MeasureDatabaseWorkWithin).
// form runs before each attempt, outside the measurement, and must set up a
// fresh request whose work is comparable to the last one's.
func (s *studyHarness) workRepeatablePost(what string, budget int64, path string, form func() url.Values) {
	s.t.Helper()
	var values url.Values
	work := testutil.MeasureDatabaseWorkWithin(s.t, s.ctx, s.store.Pool(), budget,
		func() { values = form() },
		func() { requireAnswer(s.t, what, s.post(path, values), http.StatusSeeOther) })
	s.requireWorkWithin(what, budget, work)
}

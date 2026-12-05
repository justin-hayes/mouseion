//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// workWithin runs one request and holds the database work it did to budget.
// It is the database-work counterpart of within: on failure it reports the
// call, the work measured, the budget and the heaviest statements. Unlike the
// wall-clock helpers it runs in the ordinary parallel integration suite, which
// is why #3330 and #3331 can reuse it. It returns the measurement so a test can
// compare two of them; a test that only budgets the call ignores the result.
func (s *studyHarness) workWithin(what string, budget int64, request func() int, want int) testutil.DatabaseWork {
	s.t.Helper()
	var code int
	work := testutil.MeasureDatabaseWork(s.t, s.ctx, s.store.Pool(), func() { code = request() })
	s.t.Run(what+" answers", func(t *testing.T) {
		require.Equal(t, want, code)
	})
	s.t.Run(what+" stays within the work budget", func(t *testing.T) {
		work.RequireWithin(t, what, budget)
	})
	return work
}

// workPage measures a GET of path. timedPage always visits the Study page; the
// work counterpart takes the path because the measured pages (evidence, Today,
// Reported words) live on other routes.
func (s *studyHarness) workPage(what string, budget int64, path string) testutil.DatabaseWork {
	s.t.Helper()
	return s.workWithin(what, budget, func() int { return getAs(s.t, s.h, path, s.cookies).Code }, http.StatusOK)
}

// workPost measures a form post. It mirrors timedPost, which answers with a
// redirect.
func (s *studyHarness) workPost(what string, budget int64, path string, form url.Values) {
	s.t.Helper()
	s.workWithin(what, budget, func() int { return s.post(path, form).Code }, http.StatusSeeOther)
}

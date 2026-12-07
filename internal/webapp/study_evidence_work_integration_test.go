//go:build integration

package webapp

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestStudyEvidenceWorkOnTheScaleLibrary is the database-work counterpart of
// TestStudyEvidencePageStaysFastOnTheScaleLibrary. It seeds the same fixture,
// makes one warm-up request, and holds the next request's shared and temporary
// block work to a budget. It runs in the ordinary parallel integration suite.
//
// The budget is about three times the value measured when the case was
// written; the measured value is recorded beside it. A per-Encounter pass that
// does not scale reads the corpus once per Encounter and fails here.
func TestStudyEvidenceWorkOnTheScaleLibrary(t *testing.T) {
	t.Parallel()
	s := newScaleWorkStudyHarness(t)
	s.seedEvidenceScale()

	// Background preparation must be settled before measuring, because
	// pg_stat_statements counts every statement in the test's database.
	testutil.Eventually(t, 60*time.Second, "preparation to settle", s.settled)

	// A first request warms the connection pool and Postgres plans; the
	// measured request is the page as a learner sees it repeatedly.
	warm := getAs(t, s.h, "/de/study/evidence", s.cookies)
	require.Equal(t, http.StatusOK, warm.Code)

	// measured 78,049-78,051 blocks; re-reading the Read spans' occurrences for
	// only the first 100 Read span pieces measured 1,038,728
	page := s.workRepeatablePage("the Study evidence page", 235_000, "/de/study/evidence")
	shown := evidenceRow(t, page.Body.String(), "Mature, in a form Study has shown")
	numbers := evidenceNumbers(t, shown)
	require.Len(t, numbers, 3)
	encounters, err := strconv.ParseInt(numbers[0], 10, 64)
	require.NoError(t, err)
	lookups, err := strconv.ParseInt(numbers[1], 10, 64)
	require.NoError(t, err)
	require.Positive(t, encounters+lookups, "the page counts a word Mature in a form Study has shown")
}

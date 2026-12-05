//go:build integration && budget

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// evidenceScaleDeadline is how long the Study evidence page may take on the
// evidence-scale fixture. The language-wide derivation reads every Encounter in the
// Books, so unlike the candidate pages it grows with text already read. On the
// fixture it measured about 2.6 s before the fixes here and about 0.85-1.0 s
// after them on a 16-core machine; the budget keeps headroom for a loaded CI machine
// while still catching a return to an unscalable pass.
const evidenceScaleDeadline = 1500 * time.Millisecond

// TestStudyEvidencePageStaysFastOnTheScaleLibrary measures the language-wide
// derived read on months of reading: four novel-length analysed Books, 5,000
// placed Read spans over most of their 400,000 tokens, 3,000 resolved Lookups
// and 3,000 words of Study history.
//
//nolint:paralleltest // it holds page requests to wall-clock budgets, which concurrent tests would distort.
func TestStudyEvidencePageStaysFastOnTheScaleLibrary(t *testing.T) {
	s := newStudyHarness(t)
	s.seedEvidenceScale()

	// A first request warms the connection pool and Postgres plans; the timed
	// request is the page as a learner sees it repeatedly.
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study/evidence", s.cookies).Code)
	started := time.Now()
	page := getAs(t, s.h, "/de/study/evidence", s.cookies)
	elapsed := time.Since(started)
	t.Logf("the Study evidence page over %d Books (%d tokens), %d spans and %d lookups took %s",
		evidenceScaleBooks, evidenceScaleBooks*evidenceScaleSentencesPerBook*evidenceScaleTokensPerSentence,
		evidenceScaleBooks*evidenceScaleSpansPerBook, evidenceScaleLookups, elapsed)
	require.Equal(t, http.StatusOK, page.Code)
	require.Contains(t, page.Body.String(), `data-study-state="Mature, in a form Study has shown"`)
	require.Less(t, elapsed, evidenceScaleDeadline, "the Study evidence page took %s", elapsed)
}

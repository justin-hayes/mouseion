//go:build integration

package webapp

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStudyBatchWorkOnTheScaleLibrary is the database-work counterpart of
// TestStudyBatchScreenAndActionsAvoidTheFullCandidateScanOnTheScaleLibrary. It
// seeds the same fixture and holds the new-batch screen, decline, and take to a
// block budget each. It runs in the ordinary parallel integration suite, so a
// return to the full Study candidate scan (#2707) fails a blocking check.
//
// Each budget is about three times the measured value recorded beside it. The
// full candidate scan measured twenty times or more each bounded call.
func TestStudyBatchWorkOnTheScaleLibrary(t *testing.T) {
	t.Parallel()
	s := newScaleWorkStudyHarness(t)
	s.preparedTwelve()
	s.inflateLibrary(studyScaleIdentities)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.settle()
	s.quiesce()

	// measured 112-127 blocks; the full candidate scan measured 6,513
	s.workPage("the new-batch screen", 400, "/de/study")
	require.Equal(t, 1, s.ledger().Offered)
	// measured 66 blocks; the full candidate scan measured 6,467
	s.workPost("declining the batch", 200, "/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	require.Equal(t, 1, s.ledger().Declined)
	// measured 113-154 blocks; the full candidate scan measured 6,514
	s.workPage("the finished state after declining", 470, "/de/study")
	// measured 333-342 blocks; the full candidate scan measured 8,032
	s.workPost("taking the declined batch", 1_050, "/study/batches/take", url.Values{"language": {"de"}})
	progress := s.progress()
	lemmas := make([]string, len(progress))
	for i, word := range progress {
		lemmas[i] = word.CanonicalLemma
	}
	require.ElementsMatch(t, twelveWords[:10], lemmas, "the batch is the ten words that are ready, first in stream order")
}

//go:build integration

package webapp

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStudyBatchWorkOnTheScaleLibrary is the database-work counterpart of
// TestStudyBatchScreenAndActionsAvoidTheFullCandidateScanOnTheScaleLibrary. It
// clones the same fixture and holds the new-batch screen, decline, and take to a
// block budget each. It runs in the ordinary parallel integration suite, so a
// return to the full Study candidate scan (#2707) fails a blocking check.
//
// Each budget is about three times the measured value recorded beside it. The
// full candidate scan measured twenty times or more each bounded call.
func TestStudyBatchWorkOnTheScaleLibrary(t *testing.T) {
	t.Parallel()
	s := newScaleLibraryStudyHarness(t, studyScaleIdentities)
	s.clock.Set(berlinTime(t, 25, 9))
	s.settle()

	// measured 112-127 blocks; the full candidate scan measured 6,513
	s.workPage("the new-batch screen", 400)
	require.Equal(t, 1, s.ledger().Offered)
	// measured 66 blocks; the full candidate scan measured 6,467
	s.workPost("declining the batch", 200, "/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	require.Equal(t, 1, s.ledger().Declined)
	// measured 544-591 blocks (346 before #3829, when the Screening identity
	// read scanned this tiny Book's tokens at once; it now probes each Read
	// text sentence's tokens by key, which scales with the Read text rather than
	// the library); the full candidate scan measured 6,514
	s.workPage("the finished state after declining", 1_700)
	// measured 333-342 blocks; the full candidate scan measured 8,032
	s.workPost("taking the declined batch", 1_050, "/study/batches/take", url.Values{"language": {"de"}})
	progress := s.progress()
	lemmas := make([]string, len(progress))
	for i, word := range progress {
		lemmas[i] = word.CanonicalLemma
	}
	require.ElementsMatch(t, twelveWords[:10], lemmas, "the batch is the ten words that are ready, first in stream order")
}

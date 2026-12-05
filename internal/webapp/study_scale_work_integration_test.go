//go:build integration

package webapp

import (
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestStudyBatchWorkOnTheScaleLibrary is the database-work counterpart of
// TestStudyBatchScreenAndActionsAvoidTheFullCandidateScanOnTheScaleLibrary. It
// seeds the same fixture and holds the new-batch screen, decline, and take to a
// block budget each. It runs in the ordinary parallel integration suite, so a
// return to the full Study candidate scan (#2707) fails a blocking check.
func TestStudyBatchWorkOnTheScaleLibrary(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.inflateLibrary(studyScaleIdentities)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.settle()
	s.quiesce()

	// measured 2,236-2,241 blocks; the full candidate scan measured
	// 8,614-8,619, only about 3.9x the bounded plan, so the budget is 2x:
	// 3x would leave a thin margin
	s.workPage("the new-batch screen", 4_500, "/de/study")
	require.Equal(t, 1, s.ledger().Offered)
	// measured 2,070 blocks; the full candidate scan measured 8,471, only about
	// 4.1x, so the budget is 2x: 3x would leave a thin margin
	s.workPost("declining the batch", 4_200, "/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	require.Equal(t, 1, s.ledger().Declined)
	// measured 2,269-2,271 blocks; the full candidate scan measured
	// 8,668-9,972, only about 3.8-4.4x, so the budget is 2x: 3x would leave a
	// thin margin
	s.workPage("the Fluency state after declining", 4_600, "/de/study")
	// measured 2,367 blocks; the full candidate scan measured 10,064, only
	// about 4.3x, so the budget is 2x: 3x would leave a thin margin
	s.workPost("taking the declined batch", 4_800, "/study/batches/take", url.Values{"language": {"de"}})
	progress := s.progress()
	lemmas := make([]string, len(progress))
	for i, word := range progress {
		lemmas[i] = word.CanonicalLemma
	}
	require.ElementsMatch(t, twelveWords[:10], lemmas, "the batch is the ten words that are ready, first in stream order")
}

// TestStudyFluencyWorkOnTheScaleLibrary is the database-work counterpart of
// TestStudyFluencyPageAndResponseAvoidTheFullCandidateScanOnTheScaleLibrary. It
// seeds the same fixture and holds the Fluency page and its response to a block
// budget each.
func TestStudyFluencyWorkOnTheScaleLibrary(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.matureHaus()
	s.openFluency()
	s.inflateLibrary(studyScaleIdentities)
	s.settle()
	s.quiesce()

	card := s.shownFluencyContext()
	require.NotEmpty(t, card)

	// measured 2,657-2,665 blocks; the full candidate scan measured
	// 9,142-9,146, only about 3.4x, so the budget is 2x: 3x would leave a thin
	// margin
	s.workPage("the Fluency page", 5_400, "/de/study")
	s.clock.Advance(time.Minute)
	// measured 90-94 blocks; the injected full scan measured 6,568-6,569 when
	// the response's own batch check read the stream, so 2x keeps a tight bound
	s.workPost("answering a Fluency card", 200, "/study/fluency/responses", url.Values{"language": {"de"}, "context": {card}, "response": {"recognised"}})
}

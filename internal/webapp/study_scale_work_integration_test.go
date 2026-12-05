//go:build integration

package webapp

import (
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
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
	// settle waits for preparation to finish, but a planning job it enqueued
	// can still be running and scanning candidates; pg_stat_statements would
	// count that scan against the request. Wait for the planning jobs too, then
	// stop the River client so the jobs each measured request enqueues cannot
	// run while it is being measured.
	testutil.Eventually(t, 60*time.Second, "planning to settle", s.settled)
	require.NoError(t, s.client.Stop(s.ctx))

	// measured 2,230 blocks
	s.workPage("the new-batch screen", 6_800, "/de/study")
	assert.Equal(t, 1, s.ledger().Offered)
	// measured 2,070 blocks
	s.workPost("declining the batch", 6_300, "/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	assert.Equal(t, 1, s.ledger().Declined)
	// measured 2,280 blocks
	s.workPage("the Fluency state after declining", 6_900, "/de/study")
	// measured 2,370 blocks
	s.workPost("taking the declined batch", 7_200, "/study/batches/take", url.Values{"language": {"de"}})
	assert.Len(t, s.progress(), 10, "the batch is the ten words that are ready, first in stream order")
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
	testutil.Eventually(t, 60*time.Second, "planning to settle", s.settled)
	// Stop the River client so the preparation each measured request enqueues
	// cannot run in the test's database while it is being measured.
	require.NoError(t, s.client.Stop(s.ctx))

	card := s.shownFluencyContext()
	require.NotEmpty(t, card)

	// measured 2,665 blocks
	s.workPage("the Fluency page", 8_000, "/de/study")
	s.clock.Advance(time.Minute)
	// measured 94 blocks
	s.workPost("answering a Fluency card", 300, "/study/fluency/responses", url.Values{"language": {"de"}, "context": {card}, "response": {"recognised"}})
}

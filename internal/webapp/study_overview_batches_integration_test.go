//go:build integration

package webapp

import (
	"fmt"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *studyHarness) overviewDeRow() string {
	s.t.Helper()
	_, rows := s.overviewRows()
	return rows["de"]
}

func TestStudyOverviewShowsTheBatchesLeftUnderTheCap(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	assert.Contains(t, s.overviewDeRow(), "3 batches left")

	s.seedLedger("2026-11-25", 2)
	assert.Contains(t, s.overviewDeRow(), "1 batch left")
	assert.NotContains(t, s.overviewDeRow(), "1 batches")
}

func TestStudyOverviewCountsTakenAndDeclinedBatchesAgainstWhatIsLeft(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.page() // records offer 1
	s.take()
	s.gradeAll()
	assert.Contains(t, s.overviewDeRow(), "2 batches left", "a taken batch is used")

	s.page() // records offer 2
	s.post("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"2"}})
	assert.Equal(t, 1, s.ledger().Declined)
	assert.Contains(t, s.overviewDeRow(), "1 batch left", "a declined batch is used too")
}

func TestStudyOverviewShowsNoneTodayWhenTheCapIsReached(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.seedLedger("2026-11-25", 3)
	row := s.overviewDeRow()
	assert.Contains(t, row, "None today")
	assert.NotContains(t, row, "batches left")
}

func TestStudyOverviewShowsBatchesLeftUnderEachBrakeThreshold(t *testing.T) {
	t.Parallel()
	cases := []struct {
		reviews int
		want    string
	}{
		{99, "3 batches left"},
		{100, "1 batch left"},
		{149, "1 batch left"},
		{150, "None today"},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%d forecast reviews", tc.reviews), func(t *testing.T) {
			s := newStudyHarness(t)
			s.preparedTwelve()
			s.clock.Set(berlinTime(t, 25, 9, 0))
			s.seedReviews(tc.reviews, berlinTime(t, 26, 9, 0))
			require.Contains(t, s.overviewDeRow(), tc.want)
		})
	}
}

func TestStudyOverviewShowsTheBatchesThatWillBeOnOfferBeforeTheReviewsAreFinished(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.seedReviews(3, berlinTime(t, 25, 8, 0))
	row := s.overviewDeRow()
	assert.Contains(t, row, "3 reviews due")
	assert.Contains(t, row, "3 batches left")
}

func TestStudyOverviewRecordsNoBatchOffer(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.overviewRows()
	s.overviewRows()
	assert.Zero(t, s.ledger().Offered, "only showing the batch on Today records an offer")
}

func TestStudyOverviewShowsNoBatchFigureForAnUnservedLanguage(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWithout(t, "xx")
	s.prepared()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.seedWord("xx", "unserved", "review", berlinTime(t, 26, 8, 0), nil)
	_, rows := s.overviewRows()
	assert.NotContains(t, rows["xx"], "batches left")
	assert.NotContains(t, rows["xx"], "None today")
}

func TestStudyOverviewIgnoresYesterdaysBatches(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.seedLedger("2026-11-24", 3)
	assert.Contains(t, s.overviewDeRow(), "3 batches left")
}

func TestStudyOverviewCountsTheReadyWordsBeyondTodaysBatches(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	assert.NotContains(t, s.overviewDeRow(), "more new word", "three batches left will take all twelve")

	s.seedLedger("2026-11-25", 2)
	assert.Contains(t, s.overviewDeRow(), "2 more new words are ready", "one batch of ten is left")
}

func TestStudyOverviewCountsEveryReadyWordWhenNoBatchIsLeftToday(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.seedLedger("2026-11-25", 3)
	assert.Contains(t, s.overviewDeRow(), "12 more new words are ready")
}

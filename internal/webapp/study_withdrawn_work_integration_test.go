//go:build integration

package webapp

import (
	"fmt"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// Opening Study with a few and with many withdrawn words. Each is withdrawn
// with unpreparable material, the costliest word to check: its whole evidence
// is compared against what the failed attempt saw.
const (
	fewWithdrawnWords  = 10
	manyWithdrawnWords = 200
)

// TestStudyTodayWorkDoesNotGrowWithWithdrawnWords holds that opening Study does
// no per-withdrawn-word evidence check: the background check returns withdrawn
// words (ADR 0134 §6), so Today's cost does not grow with how many there are.
// Both fixtures hold the same twelve words in review; only the withdrawn count
// differs. Before #3830 the page checked every withdrawn word inline, which
// took 38 s for 57 German words on a deployed library. The withdrawn rows
// still cost a little to list, so the factor allows some growth; a check per
// word fails the work budget at either count.
func TestStudyTodayWorkDoesNotGrowWithWithdrawnWords(t *testing.T) {
	t.Parallel()
	few := todayWithWithdrawnWords(t, fewWithdrawnWords)
	many := todayWithWithdrawnWords(t, manyWithdrawnWords)

	require.Positive(t, few.Total)
	factor := float64(many.Total) / float64(few.Total)
	t.Logf("Today: %d blocks with %d withdrawn words and %d blocks with %d: factor %.2f",
		few.Total, fewWithdrawnWords, many.Total, manyWithdrawnWords, factor)
	// measured factor 1.31, from listing the extra withdrawn rows; checking
	// them inline costs about 190 blocks a word, a factor above 10 here
	require.LessOrEqual(t, factor, 2.0, "Today touched %d blocks with %d withdrawn words and %d with %d, %.2f times as much",
		few.Total, fewWithdrawnWords, many.Total, manyWithdrawnWords, factor)
}

// todayWithWithdrawnWords prepares twelve words, introduces them and moves to
// the next day so they are due, adds withdrawn words with unpreparable
// material, and measures Today. Each count gets its own harness, so the
// measurements share no database.
func todayWithWithdrawnWords(t *testing.T, withdrawn int) testutil.DatabaseWork {
	t.Helper()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9))
	s.preparedTwelve()
	s.introduceAllGotIt()
	s.clock.Advance(24 * time.Hour)
	s.seedWithdrawnWords(withdrawn)
	// Settle, which opens Today and works the jobs it queues, so the measured
	// request's own jobs cannot run during it.
	s.settle()
	require.NotEmpty(t, s.currentCard().ID, "a review is due, so Today verifies the next due word")

	// measured 327 blocks with 10 withdrawn words and 429 with 200; checking
	// them inline measured 2,187 with 10, about 190 blocks a word, so about
	// three times headroom over the larger measurement
	work, _ := s.workPage(fmt.Sprintf("Today with %d withdrawn words", withdrawn), 1_300)
	still := 0
	for _, word := range s.progress() {
		if word.Withdrawn {
			still++
		}
	}
	require.Equal(t, withdrawn, still, "opening Study returns no withdrawn word")
	return work
}

// seedWithdrawnWords adds n words withdrawn for having no suitable context,
// each with unpreparable material, as a screened word without a passing
// sentence is.
func (s *studyHarness) seedWithdrawnWords(n int) {
	s.t.Helper()
	s.seedReviews(n, s.clock.Now())
	s.exec(`UPDATE study_progress SET withdrawn_at = $2, withdrawn_reason = 'no_suitable_context'
 WHERE owner_id = $1 AND canonical_lemma LIKE 'seed%'`, s.owner.ID, s.clock.Now())
}

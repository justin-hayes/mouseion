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
	s.workPage("the new-batch screen", 400)
	require.Equal(t, 1, s.ledger().Offered)
	// measured 66 blocks; the full candidate scan measured 6,467
	s.workPost("declining the batch", 200, "/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	require.Equal(t, 1, s.ledger().Declined)
	// measured 113-154 blocks; the full candidate scan measured 6,514
	s.workPage("the Fluency state after declining", 470)
	// measured 333-342 blocks; the full candidate scan measured 8,032
	s.workPost("taking the declined batch", 1_050, "/study/batches/take", url.Values{"language": {"de"}})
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
// budget each, about three times the measured value recorded beside it.
func TestStudyFluencyWorkOnTheScaleLibrary(t *testing.T) {
	t.Parallel()
	s := newScaleWorkStudyHarness(t)
	s.matureHaus()
	s.openFluency()
	s.inflateLibrary(studyScaleIdentities)
	s.settle()
	s.quiesce()

	require.NotEmpty(t, s.shownFluencyContext())

	// measured 192-257 blocks; the full candidate scan measured 6,639
	s.workPage("the Fluency page", 780)
	// measured 43-49 blocks; the injected full scan measured 7,791 when the
	// response's own batch check read the stream. Each attempt answers the card
	// shown then, so a repeat is an equivalent answer; before each attempt the
	// previous ones must have recorded theirs, so a cheaper no-op (a locked or
	// unknown context also redirects) cannot pass for an answer.
	answered := 0
	s.workRepeatablePost("answering a Fluency card", 150, "/study/fluency/responses", func() url.Values {
		require.Equal(t, answered, s.fluencyResponses(), "every earlier attempt recorded its answer")
		answered++
		s.clock.Advance(time.Minute)
		card := s.shownFluencyContext()
		require.NotEmpty(t, card)
		return url.Values{"language": {"de"}, "context": {card}, "response": {"recognised"}}
	})
	t.Run("every measured answer is recorded", func(t *testing.T) {
		require.Equal(t, answered, s.fluencyResponses())
	})
}

// fluencyResponses counts the learner's recorded Fluency answers.
func (s *studyHarness) fluencyResponses() int {
	s.t.Helper()
	var responses int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_fluency_response WHERE owner_id=$1`, s.owner.ID).Scan(&responses))
	return responses
}

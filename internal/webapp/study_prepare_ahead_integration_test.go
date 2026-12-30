//go:build integration

package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyPrepareAheadMakesYesterdaysReadingReadyForTheNewPlan holds A3: the
// 03:00 prepare-ahead job prepares yesterday's reading and works its queue
// without any Study page being opened or a daily plan being made, so the 05:00
// rollover's new plan holds the word met in that reading.
func TestStudyPrepareAheadMakesYesterdaysReadingReadyForTheNewPlan(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("baum")}))

	// Day one: the learner reads a Book; no Study page is opened.
	s.clock.Set(berlinTime(t, 25, 9))
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "baum", UPOS: "NOUN", Occurrences: 1})
	s.clearBookReadText(t, book)
	s.readWholeBook(t, book)

	// 03:00 on the next day: the prepare-ahead job runs and queues one plan for
	// the served language. Only the queued work is worked: no plan is
	// synthesized, so a no-op worker would leave the word unprepared.
	s.clock.Set(berlinTime(t, 26, 3))
	planJobsBefore := s.planJobsFor("de")
	require.NoError(t, s.prepareAhead.Work(s.ctx, &river.Job[study.StudyPrepareAheadArgs]{Args: study.StudyPrepareAheadArgs{}}))
	require.Equal(t, planJobsBefore+1, s.planJobsFor("de"), "the prepare-ahead job queues one plan for the served language")
	require.NoError(t, s.workQueuedPreparation())

	var plans int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM study_day_plan WHERE owner_id=$1`, s.owner.ID).Scan(&plans))
	assert.Zero(t, plans, "prepare-ahead and its queue make no daily plan")

	// 05:00 rollover: the new day's plan holds the word met in reading.
	s.clock.Set(berlinTime(t, 26, 5))
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))

	plan := s.dayPlan("de", "2026-11-26")
	entries := newWordEntries(plan)
	require.Len(t, entries, 1, "the word met in reading is in the new plan")
	assert.Equal(t, "baum", entries[0].Item.CanonicalLemma)
	assert.Empty(t, s.progress(), "no Study page was opened to introduce a word")
}

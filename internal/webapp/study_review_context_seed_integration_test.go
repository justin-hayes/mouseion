//go:build integration

package webapp

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// agreeingFluencyIDs names the learner's agreeing Fluency contexts.
func (s *studyHarness) agreeingFluencyIDs() []string {
	s.t.Helper()
	var ids []string
	for _, item := range s.fluencyContexts() {
		if item.Agreement == domain.FluencyAgrees {
			ids = append(ids, item.ID)
		}
	}
	return ids
}

// seededCopies counts the Review contexts copied from each Fluency context.
func (s *studyHarness) seededCopies() map[string]int {
	s.t.Helper()
	copies := map[string]int{}
	for _, item := range s.reviewContexts() {
		if item.SeededFromFluencyContextID != "" {
			copies[item.SeededFromFluencyContextID]++
		}
	}
	return copies
}

// waitForIdleStudyJobs waits until no Study job is waiting or running, so a
// pass run by hand reads settled Fluency contexts.
func (s *studyHarness) waitForIdleStudyJobs() {
	s.t.Helper()
	testutil.Eventually(s.t, 60*time.Second, "Study jobs to settle", func() (bool, string) {
		var live int
		require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM river_job WHERE queue = $1 AND state IN ('available', 'pending', 'running', 'retryable', 'scheduled')`, study.Queue).Scan(&live))
		return live == 0, "Study jobs are still live"
	})
}

func TestStudyReviewContextSeedPassCopiesEveryAgreeingFluencyContextOnce(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	// One occurrence answers "another sense": it is never copied.
	s.provider.disagree["Mara ist nicht mit dem hauses."] = true
	word := s.matureHaus()
	s.openFluency()
	s.waitForIdleStudyJobs()
	agreeing := s.agreeingFluencyIDs()
	require.Len(t, agreeing, domain.FluencyContextsPerWord)
	require.Greater(t, len(s.fluencyContexts()), len(agreeing), "a disagreeing Fluency context exists")
	require.Empty(t, s.reviewContexts())
	asked := len(s.provider.fluencyRequests())

	worker := &study.ReviewContextSeedWorker{Store: s.store}
	require.NoError(t, worker.Work(s.ctx, &river.Job[study.SeedReviewContextsArgs]{}))
	assert.Len(t, s.provider.fluencyRequests(), asked, "the pass makes no provider call")
	copies := s.seededCopies()
	assert.Len(t, copies, len(agreeing), "only the agreeing contexts are copied")
	for _, id := range agreeing {
		assert.Equal(t, 1, copies[id], "every agreeing Fluency context has exactly one copy")
	}
	assert.Len(t, s.reviewContexts(), len(agreeing))

	// A rerun, by learner or by word, copies nothing.
	require.NoError(t, worker.Work(s.ctx, &river.Job[study.SeedReviewContextsArgs]{}))
	require.NoError(t, worker.Work(s.ctx, &river.Job[study.SeedReviewContextsArgs]{Args: study.SeedReviewContextsArgs{OwnerID: s.owner.ID, ProgressID: word.ID}}))
	assert.Len(t, s.reviewContexts(), len(agreeing), "a rerun inserts nothing")

	// The word's Mature reviews use the copies in rank order.
	contexts := s.reviewContexts()
	best := contexts[0]
	for _, item := range contexts[1:] {
		best = minRankedContext(best, item)
	}
	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, card.Context)
	assert.Equal(t, best.ID, card.Context.ID, "the lowest step, then the tie-breaks, is used first")
}

// minRankedContext is the context of the two used first: by step, then age,
// then occurrence.
func minRankedContext(a, b domain.ReviewContext) domain.ReviewContext {
	next, _ := domain.NextReadyReviewContext([]domain.ReviewContext{a, b}, []domain.StudyBookReadText{
		{BookID: a.BookID, Ranges: []domain.StudyReadRange{{Start: 0, End: domain.StudyReadToEnd}}},
		{BookID: b.BookID, Ranges: []domain.StudyReadRange{{Start: 0, End: domain.StudyReadToEnd}}},
	})
	return next
}

func TestStudyFluencyPreparationQueuesTheSeedPassBesideOneAheadPreparation(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true, seedPass: true})
	s.matureHaus()
	asked := len(s.provider.fluencyRequests())
	s.openFluency()

	// Fluency preparation queues the pass, and one-ahead preparation runs
	// beside it; between them every agreeing context is copied exactly once.
	testutil.Eventually(t, 60*time.Second, "every agreeing Fluency context copied", func() (bool, string) {
		copies := s.seededCopies()
		for _, id := range s.agreeingFluencyIDs() {
			if copies[id] == 0 {
				return false, "a Fluency context is not copied yet"
			}
		}
		return true, ""
	})
	s.waitForIdleStudyJobs()
	for id, count := range s.seededCopies() {
		assert.Equal(t, 1, count, "Fluency context %s is copied once", id)
	}
	assert.Greater(t, len(s.provider.fluencyRequests()), asked, "Fluency itself asked the provider")
}

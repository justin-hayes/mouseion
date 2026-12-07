//go:build integration

package webapp

import (
	"fmt"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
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

// onceEach is the copy count expected when every named Fluency context is
// copied exactly once.
func onceEach(ids []string) map[string]int {
	copies := make(map[string]int, len(ids))
	for _, id := range ids {
		copies[id] = 1
	}
	return copies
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
	afterFirst := s.seededCopies()
	require.NoError(t, worker.Work(s.ctx, &river.Job[study.SeedReviewContextsArgs]{}))
	require.NoError(t, worker.Work(s.ctx, &river.Job[study.SeedReviewContextsArgs]{Args: study.SeedReviewContextsArgs{OwnerID: s.owner.ID, ProgressID: word.ID}}))
	contexts := s.reviewContexts()

	t.Run("every agreeing Fluency context, and only those, is copied once", func(t *testing.T) {
		require.Equal(t, onceEach(agreeing), afterFirst)
	})
	t.Run("a rerun by learner or by word inserts nothing", func(t *testing.T) {
		require.Len(t, contexts, len(agreeing))
	})
	t.Run("the pass makes no provider call", func(t *testing.T) {
		require.Len(t, s.provider.fluencyRequests(), asked)
	})
	t.Run("the word's Mature review uses the copies in rank order", func(t *testing.T) {
		best := contexts[0]
		for _, item := range contexts[1:] {
			best = minRankedContext(best, item)
		}
		s.makeReviewDue(word.ID)
		card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
		require.NoError(t, err)
		require.NotNil(t, card.Context)
		require.Equal(t, best.ID, card.Context.ID)
	})
}

// minRankedContext is the context of the two used first: by step, then
// occurrence.
func minRankedContext(a, b domain.ReviewContext) domain.ReviewContext {
	next, _ := domain.NextReadyReviewContext([]domain.ReviewContext{a, b}, []domain.StudyBookReadText{
		{BookID: a.BookID, Ranges: []domain.StudyReadRange{{Start: 0, End: domain.StudyReadToEnd}}},
		{BookID: b.BookID, Ranges: []domain.StudyReadRange{{Start: 0, End: domain.StudyReadToEnd}}},
	})
	return next
}

// copyableFluencyIDs names the agreeing Fluency contexts a seed may still copy:
// those whose occurrence no provider-assessed Review context of the word holds.
func (s *studyHarness) copyableFluencyIDs() []string {
	s.t.Helper()
	assessed := map[string]bool{}
	for _, item := range s.reviewContexts() {
		if item.SeededFromFluencyContextID == "" {
			assessed[fmt.Sprintf("%s/%d/%d", item.AnalysisRunID, item.SentenceOrdinal, item.TokenOrdinal)] = true
		}
	}
	var ids []string
	for _, item := range s.fluencyContexts() {
		if item.Agreement == domain.FluencyAgrees && !assessed[fmt.Sprintf("%s/%d/%d", item.AnalysisRunID, item.SentenceOrdinal, item.TokenOrdinal)] {
			ids = append(ids, item.ID)
		}
	}
	return ids
}

func TestStudyFluencyPreparationQueuesTheSeedPassBesideOneAheadPreparation(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true, seedPass: true})
	word := s.matureHaus()
	// Due now, so opening Today queues one-ahead preparation for the word
	// beside the Fluency preparation that queues the pass.
	s.makeReviewDue(word.ID)
	s.openFluency()
	s.waitForIdleStudyJobs()
	copyable := s.copyableFluencyIDs()
	require.NotEmpty(t, copyable)
	var oneAheadJobs int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM river_job WHERE kind = $1`, (study.PrepareReviewContextArgs{}).Kind()).Scan(&oneAheadJobs))

	t.Run("one-ahead preparation ran", func(t *testing.T) {
		require.Positive(t, oneAheadJobs)
	})
	t.Run("between them every copyable Fluency context is copied exactly once", func(t *testing.T) {
		require.Equal(t, onceEach(copyable), s.seededCopies())
	})
}

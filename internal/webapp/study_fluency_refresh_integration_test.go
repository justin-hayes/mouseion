//go:build integration

package webapp

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dropFluencyJobs clears the finished Fluency jobs so the word can be prepared
// again without waiting out River's completed-job retention.
func (s *studyHarness) dropFluencyJobs() {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `DELETE FROM river_job WHERE kind='study_prepare_fluency'`)
	require.NoError(s.t, err)
}

func TestStudyFluencyContextWhoseSentenceChangedIsReplaced(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	s.openFluency()
	var stale domain.FluencyContext
	for _, item := range s.fluencyContexts() {
		if item.Agreement == domain.FluencyAgrees {
			stale = item
			break
		}
	}
	require.NotEmpty(t, stale.ID)
	require.NoError(t, s.store.RecordStudyFluencyResponse(s.ctx, s.owner.ID, domain.FluencyResponseRecord{
		ContextID: stale.ID, Response: domain.FluencyRecognised, RespondedAt: s.clock.Now(),
	}))
	bookID := s.material(word.MaterialID).BookID
	requests := len(s.provider.fluencyRequests())
	s.dropFluencyJobs()

	// The Analysis update makes the context's sentence whole, keeping the
	// token's locator.
	newRun := s.republish(bookID, "")
	s.changeSentenceText(newRun, stale.Sentence, wholeSentence)
	s.page()
	require.NoError(t, s.planner.EnqueueFluencyPreparation(s.ctx, s.owner.ID, "de"))

	testutil.Eventually(t, 60*time.Second, "the changed context to be replaced", func() (bool, string) {
		agreeing := 0
		for _, item := range s.fluencyContexts() {
			if item.ID == stale.ID {
				return false, "the fragment is still shown"
			}
			if item.Agreement == domain.FluencyAgrees {
				agreeing++
			}
		}
		return agreeing >= domain.FluencyContextsPerWord, "contexts are still being prepared"
	})
	assert.Greater(t, len(s.provider.fluencyRequests()), requests, "the freed slot is prepared")
	responses, err := s.store.ListStudyFluencyResponses(s.ctx, s.owner.ID, stale.ID)
	require.NoError(t, err)
	require.Len(t, responses, 1, "an earlier response stays with the dropped context")
}

func TestStudyFluencyContextWhoseSentenceIsUnchangedIsStillShownWithoutAProviderCall(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	s.openFluency()
	before := s.fluencyContexts()
	requests := len(s.provider.fluencyRequests())
	require.NoError(t, s.client.Stop(s.ctx))
	s.dropFluencyJobs()

	// An Analysis update that keeps every sentence as it was.
	s.republish(s.material(word.MaterialID).BookID, "")
	s.page()

	after := s.fluencyContexts()
	assert.ElementsMatch(t, contextIDs(before), contextIDs(after), "an unchanged sentence keeps its context")
	assert.Len(t, s.provider.fluencyRequests(), requests, "an unchanged sentence asks no provider")
	assert.Zero(t, s.fluencyJobRows(), "an unchanged sentence asks for no new context")
}

func contextIDs(contexts []domain.FluencyContext) []string {
	ids := make([]string, 0, len(contexts))
	for _, item := range contexts {
		ids = append(ids, item.ID)
	}
	return ids
}
